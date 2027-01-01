package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

type strictShareeInvalidState struct {
	invite      *strictXMLNode
	homes       map[string]map[string]bool
	collections map[string]map[string]string
}

func strictShareeCollectionState(ctx context.Context, flow *strictShareeProfileFlow, cl *client.Client, collection string, baseline, owned map[string]bool) (map[string]string, error) {
	resources, err := strictSharingNotificationResources(ctx, cl, collection)
	if err != nil {
		return nil, err
	}
	state := map[string]string{}
	for _, resource := range resources {
		response, err := strictSharingRequest(ctx, cl, "GET", resource.href, nil, "")
		if err != nil {
			return nil, err
		}
		if response.Status == http.StatusNotFound {
			continue
		}
		if response.Status != http.StatusOK {
			return nil, fmt.Errorf("notification GET %s returned HTTP %d", resource.href, response.Status)
		}
		state[resource.href] = string(response.Body)
		if !baseline[resource.href] && strings.Contains(string(response.Body), flow.token) {
			owned[resource.href] = true
		}
	}
	return state, nil
}

func strictShareeCaptureInvalidState(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow) (strictShareeInvalidState, error) {
	state := strictShareeInvalidState{homes: map[string]map[string]bool{}, collections: map[string]map[string]string{}}
	invite, err := strictSharingReadPropertyNode(ctx, t.Client, flow.ownerPath, strictSharingPropertyName{space: calendarserverNS, local: "invite"}, true)
	if err != nil {
		return state, err
	}
	state.invite = invite
	ownerCollection, err := strictShareeCollectionState(ctx, flow, t.Client, flow.ownerNotifications, flow.ownerBaseline, flow.ownerOwned)
	if err != nil {
		return state, err
	}
	state.collections["owner"] = ownerCollection
	for _, recipient := range flow.recipients {
		home, err := strictShareeHomeMembers(ctx, recipient.cl, recipient.home)
		if err != nil {
			return state, err
		}
		state.homes[recipient.name] = home
		collection, err := strictShareeCollectionState(ctx, flow, recipient.cl, recipient.notifications, recipient.baseline, recipient.owned)
		if err != nil {
			return state, err
		}
		state.collections[recipient.name] = collection
	}
	return state, nil
}

func strictShareeStringMapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if b[key] != value {
			return false
		}
	}
	return true
}

func strictShareeAssertInvalidUnchanged(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow, before strictShareeInvalidState, label string) error {
	after, err := strictShareeCaptureInvalidState(ctx, t, flow)
	if err != nil {
		return err
	}
	if !strictNotificationXMLEqual(before.invite, after.invite) {
		t.Errorf("%s changed owner invite state", label)
		return fmt.Errorf("%s changed owner invite state", label)
	}
	for name, home := range before.homes {
		if !strictNotificationMembersEqual(home, after.homes[name]) {
			t.Errorf("%s changed %s home mounts", label, name)
			return fmt.Errorf("%s changed home mounts", label)
		}
	}
	for name, collection := range before.collections {
		if !strictShareeStringMapsEqual(collection, after.collections[name]) {
			t.Errorf("%s changed %s notifications", label, name)
			return fmt.Errorf("%s changed notifications", label)
		}
	}
	return nil
}

func strictShareeInvalidCleanup(ctx context.Context, t *harness.T, flow *strictShareeProfileFlow) {
	if flow.cleaned {
		return
	}
	cleanupCtx, cancel := harness.CleanupContext(ctx, 20*time.Second)
	defer cancel()
	if err := strictShareeCleanup(cleanupCtx, t, flow); err != nil {
		t.Errorf("19h.6 deferred cleanup: %v", err)
	}
}

func strictShareeInvalidFlowNew(ctx context.Context, t *harness.T, recipients []*strictShareeRecipient, ownerNotifications, profile string) (*strictShareeProfileFlow, error) {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-sharee-invalid-"+profile, "VEVENT")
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
	flow := &strictShareeProfileFlow{label: "19h.6", calendar: calendar, token: t.Fixtures.Path("strict-sharee-invalid-" + profile), ownerPath: ownerPath, ownerNotifications: ownerNotifications, ownerOwned: map[string]bool{}, recipients: recipients}
	ready := false
	defer func() {
		if !ready {
			strictShareeInvalidCleanup(ctx, t, flow)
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

func strictShareeShareXML(contents string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><CS:share xmlns:CS="` + csNS + `" xmlns:D="DAV:">` + contents + `</CS:share>`)
}

func strictShareeInvalidShareRun(ctx context.Context, t *harness.T, recipients []*strictShareeRecipient, ownerNotifications string) error {
	flow, err := strictShareeInvalidFlowNew(ctx, t, recipients, ownerNotifications, "share")
	if err != nil {
		return err
	}
	defer strictShareeInvalidCleanup(ctx, t, flow)
	second, third := flow.recipients[0], flow.recipients[1]
	bob, charlie := xmlEsc(second.address), xmlEsc(third.address)
	for _, request := range []struct {
		name  string
		body  []byte
		empty bool
	}{
		{name: "empty-share", body: strictShareeShareXML(""), empty: true},
		{name: "wrong-root", body: []byte(`<CS:not-share xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:set><D:href>` + bob + `</D:href><CS:read/></CS:set></CS:not-share>`)},
		{name: "set-missing-href", body: strictShareeShareXML(`<CS:set><CS:read/></CS:set>`)},
		{name: "set-multiple-hrefs", body: strictShareeShareXML(`<CS:set><D:href>` + bob + `</D:href><D:href>` + charlie + `</D:href><CS:read/></CS:set>`)},
		{name: "set-missing-access", body: strictShareeShareXML(`<CS:set><D:href>` + bob + `</D:href></CS:set>`)},
		{name: "set-multiple-access", body: strictShareeShareXML(`<CS:set><D:href>` + bob + `</D:href><CS:read/><CS:read-write/></CS:set>`)},
		{name: "set-unknown-access", body: strictShareeShareXML(`<CS:set><D:href>` + bob + `</D:href><CS:write/></CS:set>`)},
		{name: "remove-missing-href", body: strictShareeShareXML(`<CS:remove/>`)},
		{name: "remove-multiple-hrefs", body: strictShareeShareXML(`<CS:remove><D:href>` + bob + `</D:href><D:href>` + charlie + `</D:href></CS:remove>`)},
		{name: "remove-with-access", body: strictShareeShareXML(`<CS:remove><D:href>` + bob + `</D:href><CS:read/></CS:remove>`)},
		{name: "unknown-sharee", body: strictShareeShareXML(`<CS:set><D:href>mailto:unknown@example.invalid</D:href><CS:read/></CS:set>`)},
		{name: "unexpected-child", body: strictShareeShareXML(`<CS:unknown/>`)},
		{name: "malformed-xml", body: []byte(`<CS:share>`)},
	} {
		before, err := strictShareeCaptureInvalidState(ctx, t, flow)
		if err != nil {
			return err
		}
		response, err := strictSharingRequest(ctx, t.Client, "POST", flow.calendar, request.body, "")
		if err != nil {
			return err
		}
		strictNoteStatus(t, "19h.6 "+request.name+" actual status", response)
		if request.empty {
			t.Notef("19h.6 prose requires one or more set/remove elements while the CS:share DTD permits an empty list; actual HTTP status recorded without choosing 400 or 403")
		}
		if err := strictShareeAssertInvalidUnchanged(ctx, t, flow, before, "19h.6 "+request.name); err != nil {
			return err
		}
	}
	if err := strictShareeCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.6 share cleanup: %v", err)
		return err
	}
	return nil
}

func strictShareeInviteUsers(invite *strictXMLNode) map[string]bool {
	users := map[string]bool{}
	for _, user := range strictXMLChildren(invite, calendarserverNS, "user") {
		for _, href := range strictXMLChildren(user, davNamespace, "href") {
			users[strings.TrimSpace(strictXMLText(href))] = true
		}
	}
	return users
}

func strictShareeMixedRun(ctx context.Context, t *harness.T, recipients []*strictShareeRecipient, ownerNotifications string) error {
	flow, err := strictShareeInvalidFlowNew(ctx, t, recipients, ownerNotifications, "mixed")
	if err != nil {
		return err
	}
	defer strictShareeInvalidCleanup(ctx, t, flow)
	second, third := flow.recipients[0], flow.recipients[1]
	before, err := strictShareeCaptureInvalidState(ctx, t, flow)
	if err != nil {
		return err
	}
	body := strictShareeShareXML(`<CS:set><D:href>` + xmlEsc(second.address) + `</D:href><CS:read-write/></CS:set><CS:set><D:href>` + xmlEsc(third.address) + `</D:href></CS:set>`)
	response, err := strictSharingRequest(ctx, t.Client, "POST", flow.calendar, body, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.6 mixed-valid-invalid actual status", response)
	after, err := strictShareeCaptureInvalidState(ctx, t, flow)
	if err != nil {
		return err
	}
	thirdState, err := strictShareeReadInviteState(ctx, t, flow.calendar, third)
	if err != nil {
		return err
	}
	secondState, err := strictShareeReadInviteState(ctx, t, flow.calendar, second)
	if err != nil {
		return err
	}
	beforeUsers := strictShareeInviteUsers(before.invite)
	afterUsers := strictShareeInviteUsers(after.invite)
	newUsers := 0
	for user := range afterUsers {
		if !beforeUsers[user] {
			newUsers++
		}
	}
	if thirdState.found || newUsers > 1 || newUsers == 1 && !secondState.found {
		t.Errorf("19h.6 mixed request created unauthorized third-sharee state: thirdFound=%v newUsers=%d secondFound=%v", thirdState.found, newUsers, secondState.found)
		return fmt.Errorf("mixed request created unauthorized state")
	}
	if !strictNotificationMembersEqual(before.homes[third.name], after.homes[third.name]) || !strictShareeStringMapsEqual(before.collections[third.name], after.collections[third.name]) {
		t.Errorf("19h.6 mixed request changed third-sharee mounts or notifications")
		return fmt.Errorf("mixed request changed third-sharee state")
	}
	t.Notef("19h.6 multi-sharee atomicity is unspecified; recorded secondFound=%v newUsers=%d without asserting rollback of the valid instruction", secondState.found, newUsers)
	if err := strictShareeCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.6 mixed cleanup: %v", err)
		return err
	}
	return nil
}

func strictShareeReplyXML(root, href, action, hosturl, uid string, includeUID bool) []byte {
	var body strings.Builder
	body.WriteString(`<CS:` + root + ` xmlns:CS="` + csNS + `" xmlns:D="DAV:">`)
	if href != "" {
		body.WriteString(`<D:href>` + xmlEsc(href) + `</D:href>`)
	}
	body.WriteString(action)
	if hosturl != "" {
		body.WriteString(`<CS:hosturl><D:href>` + xmlEsc(hosturl) + `</D:href></CS:hosturl>`)
	}
	if includeUID {
		body.WriteString(`<CS:in-reply-to>` + xmlEsc(uid) + `</CS:in-reply-to>`)
	}
	body.WriteString(`</CS:` + root + `>`)
	return []byte(body.String())
}

func strictShareeInvalidReplyRun(ctx context.Context, t *harness.T, recipients []*strictShareeRecipient, ownerNotifications string) error {
	flow, err := strictShareeInvalidFlowNew(ctx, t, recipients, ownerNotifications, "reply")
	if err != nil {
		return err
	}
	defer strictShareeInvalidCleanup(ctx, t, flow)
	second, third := flow.recipients[0], flow.recipients[1]
	instruction := []strictShareeInstruction{{recipient: second, mode: "read-write"}}
	changes := []strictShareeChange{{recipient: second, kind: "add"}}
	if err := strictShareeApply(ctx, t, flow, instruction, changes, nil); err != nil {
		return err
	}
	notifications, err := strictShareeSnapshot(ctx, t, flow, second)
	if err != nil {
		return err
	}
	uids := map[string]bool{}
	for _, notification := range notifications {
		if notification.status != "invite-deleted" {
			uids[notification.uid] = true
		}
	}
	if len(uids) != 1 {
		t.Errorf("19h.6 reply fixture has %d distinct invite UIDs, want one", len(uids))
		return fmt.Errorf("ambiguous reply fixture")
	}
	uid := ""
	for value := range uids {
		uid = value
	}
	accept := `<CS:invite-accepted/>`
	for _, request := range []struct {
		name   string
		sender *strictShareeRecipient
		body   []byte
	}{
		{name: "unknown-uid", sender: second, body: csInviteReplyBody(second.address, "unknown-"+flow.token, flow.ownerPath, "accept")},
		{name: "missing-uid", sender: second, body: strictShareeReplyXML("invite-reply", second.address, accept, flow.ownerPath, "", false)},
		{name: "missing-action", sender: second, body: strictShareeReplyXML("invite-reply", second.address, "", flow.ownerPath, uid, true)},
		{name: "both-actions", sender: second, body: strictShareeReplyXML("invite-reply", second.address, accept+`<CS:invite-declined/>`, flow.ownerPath, uid, true)},
		{name: "invalid-action", sender: second, body: strictShareeReplyXML("invite-reply", second.address, `<CS:invite-invalid/>`, flow.ownerPath, uid, true)},
		{name: "wrong-hosturl", sender: second, body: strictShareeReplyXML("invite-reply", second.address, accept, flow.ownerPath+"-unknown", uid, true)},
		{name: "missing-href", sender: second, body: strictShareeReplyXML("invite-reply", "", accept, flow.ownerPath, uid, true)},
		{name: "wrong-sharee", sender: third, body: strictShareeReplyXML("invite-reply", third.address, accept, flow.ownerPath, uid, true)},
		{name: "wrong-root", sender: second, body: strictShareeReplyXML("not-reply", second.address, accept, flow.ownerPath, uid, true)},
		{name: "malformed-xml", sender: second, body: []byte(`<CS:invite-reply>`)},
	} {
		before, err := strictShareeCaptureInvalidState(ctx, t, flow)
		if err != nil {
			return err
		}
		response, err := strictSharingRequest(ctx, request.sender.cl, "POST", request.sender.home, request.body, "")
		if err != nil {
			return err
		}
		strictNoteStatus(t, "19h.6 reply-"+request.name+" actual status", response)
		if err := strictShareeAssertInvalidUnchanged(ctx, t, flow, before, "19h.6 reply-"+request.name); err != nil {
			return err
		}
	}
	if err := strictShareeCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.6 reply cleanup: %v", err)
		return err
	}
	return nil
}

func strictShareeInvalidRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	recipients, err := strictShareeRecipients(ctx, t, env)
	if err != nil {
		return err
	}
	if err := strictShareeInvalidShareRun(ctx, t, recipients, env.ownerNotifications); err != nil {
		return err
	}
	if err := strictShareeMixedRun(ctx, t, recipients, env.ownerNotifications); err != nil {
		return err
	}
	return strictShareeInvalidReplyRun(ctx, t, recipients, env.ownerNotifications)
}
