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

func strictNotificationXMLEqual(a, b *strictXMLNode) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Name != b.Name || strings.TrimSpace(a.Text) != strings.TrimSpace(b.Text) || len(a.Children) != len(b.Children) {
		return false
	}
	aAttributes := strictSharingNotificationAttributes(a)
	bAttributes := strictSharingNotificationAttributes(b)
	if len(aAttributes) != len(bAttributes) {
		return false
	}
	for name, value := range aAttributes {
		if bAttributes[name] != value {
			return false
		}
	}
	for index := range a.Children {
		if !strictNotificationXMLEqual(a.Children[index], b.Children[index]) {
			return false
		}
	}
	return true
}

func strictNotificationAbsent(ctx context.Context, cl *client.Client, path string) error {
	response, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	if response.Status == http.StatusNotFound {
		return nil
	}
	if response.Status != http.StatusMethodNotAllowed && response.Status != http.StatusConflict && response.Status != http.StatusPreconditionFailed && response.Status != http.StatusNotImplemented {
		return fmt.Errorf("absence check GET %s returned HTTP %d", path, response.Status)
	}
	probe, err := strictSharingRequest(ctx, cl, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), "0")
	if err != nil {
		return err
	}
	if probe.Status != http.StatusNotFound {
		return fmt.Errorf("absence check %s returned GET HTTP %d and PROPFIND HTTP %d", path, response.Status, probe.Status)
	}
	return nil
}

func strictNotificationMembersEqual(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for href := range a {
		if !b[href] {
			return false
		}
	}
	return true
}

func strictNotificationCreationAttempt(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, method, name string, body []byte) error {
	collection := flow.env.shareeNotifications
	path, err := strictSharingCollectionPath(t.Client2, collection, strings.TrimSuffix(collection, "/")+"/"+name)
	if err != nil {
		return err
	}
	if err := strictNotificationAbsent(ctx, t.Client2, path); err != nil {
		t.Errorf("19h.3 %s preflight: %v", method, err)
		return err
	}
	flow.shareeOwned[path] = true
	flow.attempted = append(flow.attempted, path)
	response, err := strictSharingRequest(ctx, t.Client2, method, path, body, "")
	if err != nil {
		return err
	}
	label := "19h.3 client " + method + " notification collection"
	strictNoteStatus(t, label, response)
	if response.Status >= 200 && response.Status < 300 {
		readback, readErr := strictSharingRequest(ctx, t.Client2, "GET", path, nil, "")
		if readErr == nil {
			t.Errorf("%s unexpectedly succeeded with HTTP %d; read-back HTTP %d", label, response.Status, readback.Status)
		} else {
			t.Errorf("%s unexpectedly succeeded with HTTP %d", label, response.Status)
		}
		return fmt.Errorf("%s unexpectedly succeeded with HTTP %d", label, response.Status)
	}
	if response.Status < 400 || response.Status >= 500 {
		t.Errorf("%s returned HTTP %d, want a 4xx refusal", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	if err := strictNotificationAbsent(ctx, t.Client2, path); err != nil {
		t.Errorf("%s created state despite HTTP %d: %v", label, response.Status, err)
		return err
	}
	resources, err := strictSharingNotificationResources(ctx, t.Client2, collection)
	if err != nil {
		return err
	}
	if !strictNotificationMembersEqual(flow.shareeBaseline, strictSharingNotificationBaseline(resources)) {
		t.Errorf("%s changed the notification collection membership", label)
		return fmt.Errorf("%s changed collection membership", label)
	}
	return nil
}

func strictNotificationAllprop(ctx context.Context, t *harness.T, href string) error {
	response, err := strictSharingRequest(ctx, t.Client2, "PROPFIND", href, dav.PropfindBody(true), "0")
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19h.3 notification allprop", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19h.3 notification allprop returned HTTP %d", response.Status)
		return fmt.Errorf("19h.3 notification allprop returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return err
	}
	responseNode := strictXMLResponse(root, href)
	if responseNode == nil {
		t.Errorf("19h.3 notification allprop omitted the resource")
		return fmt.Errorf("19h.3 notification allprop omitted the resource")
	}
	if strictXMLProperty(responseNode, calendarserverNS, "notificationtype", 200) != nil {
		t.Notef("SHOULD NOT: allprop returned CS:notificationtype on %s", href)
	}
	return nil
}

func strictNotificationReadState(ctx context.Context, cl *client.Client, href string) (*strictXMLNode, *strictXMLNode, error) {
	response, err := strictSharingRequest(ctx, cl, "GET", href, nil, "")
	if err != nil {
		return nil, nil, err
	}
	if response.Status != http.StatusOK {
		return nil, nil, fmt.Errorf("notification GET returned HTTP %d", response.Status)
	}
	body, err := strictParseXML(response.Body)
	if err != nil {
		return nil, nil, err
	}
	propfind, err := strictSharingRequest(ctx, cl, "PROPFIND", href, dav.PropfindBody(false, `<CS:notificationtype xmlns:CS="`+csNS+`"/>`), "0")
	if err != nil {
		return nil, nil, err
	}
	if propfind.Status != http.StatusMultiStatus {
		return nil, nil, fmt.Errorf("notificationtype PROPFIND returned HTTP %d", propfind.Status)
	}
	root, err := strictParseXML(propfind.Body)
	if err != nil {
		return nil, nil, err
	}
	responseNode := strictXMLResponse(root, href)
	if responseNode == nil {
		return nil, nil, fmt.Errorf("notificationtype PROPFIND omitted the resource")
	}
	property := strictXMLProperty(responseNode, calendarserverNS, "notificationtype", 200)
	if property == nil {
		return nil, nil, fmt.Errorf("notificationtype PROPFIND omitted the protected property")
	}
	return body, property, nil
}

func strictNotificationPropertyAttempt(ctx context.Context, t *harness.T, href string, remove bool, beforeBody, beforeProperty *strictXMLNode) error {
	property := `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-reply/></CS:notificationtype>`
	body := dav.PropPatchSetBody(property)
	action := "set"
	if remove {
		body = dav.PropPatchRemoveBody(`<CS:notificationtype xmlns:CS="` + csNS + `"/>`)
		action = "remove"
	}
	response, err := strictSharingRequest(ctx, t.Client2, "PROPPATCH", href, body, "")
	if err != nil {
		return err
	}
	label := "19h.3 notificationtype " + action
	responseNode := strictProtectedPropupdateResponse(t, label, href, response)
	if responseNode != nil {
		propstat := strictExpectFailedPropstat(t, label, responseNode, calendarserverNS, "notificationtype", 403)
		strictExpectNo200Propstats(t, label, responseNode)
		for _, candidate := range responseNode.Propstats {
			code, statusErr := dav.StatusCode(candidate.Status)
			if statusErr == nil && code >= 200 && code < 300 {
				t.Errorf("%s contains successful propstat %d", label, code)
			}
		}
		if propstat != nil {
			code, statusErr := dav.StatusCode(propstat.Status)
			if statusErr == nil && (code < 400 || code >= 500) {
				t.Errorf("%s propstat status %d is not a 4xx failure", label, code)
			}
		}
	}
	afterBody, afterProperty, err := strictNotificationReadState(ctx, t.Client2, href)
	if err != nil {
		t.Errorf("%s read-back: %v", label, err)
		return err
	}
	if !strictNotificationXMLEqual(beforeBody, afterBody) || !strictNotificationXMLEqual(beforeProperty, afterProperty) {
		t.Errorf("%s changed the notification document or notificationtype", label)
		return fmt.Errorf("%s changed protected state", label)
	}
	return nil
}

func strictNotificationProtectionRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-notification-protection", "VEVENT")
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
	flow := &strictSharingNotificationFlow{
		env: env, calendar: calendar, token: t.Fixtures.Path("strict-notification-protection"),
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
			t.Errorf("19h.3 deferred cleanup: %v", err)
		}
	}()
	cleanup := func() error {
		err := strictSharingFlowCleanup(ctx, t, flow)
		if err == nil {
			flow.cleaned = true
		}
		return err
	}
	putBody := []byte(`<CS:notification xmlns:CS="` + csNS + `"><CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp><CS:systemstatus type="low"><CS:description>` + xmlEsc(flow.token) + `</CS:description></CS:systemstatus></CS:notification>`)
	if err := strictNotificationCreationAttempt(ctx, t, flow, "PUT", "client-put-"+flow.token+".xml", putBody); err != nil {
		return err
	}
	if err := strictNotificationCreationAttempt(ctx, t, flow, "MKCOL", "client-mkcol-"+flow.token, nil); err != nil {
		return err
	}
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", "read-write"), "19h.3 fixture CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.3 owner invite does not list the sharee")
		return fmt.Errorf("19h.3 owner invite is missing the sharee")
	}
	document, href, err := strictSharingFindNotification(ctx, t.Client2, env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("19h.3 fixture notification: %v", err)
		return err
	}
	host, err := strictSharingResolvePath(t.Client2, env.shareeNotifications, document.hostURL)
	if err != nil || strictHrefPath(host) != strictHrefPath("/"+calendar) {
		t.Errorf("19h.3 fixture notification hosturl differs: %q, %v", host, err)
		return fmt.Errorf("19h.3 fixture notification hosturl differs")
	}
	if err := strictNotificationAllprop(ctx, t, href); err != nil {
		return err
	}
	beforeBody, beforeProperty, err := strictNotificationReadState(ctx, t.Client2, href)
	if err != nil {
		return err
	}
	if err := strictNotificationPropertyAttempt(ctx, t, href, false, beforeBody, beforeProperty); err != nil {
		return err
	}
	if err := strictNotificationPropertyAttempt(ctx, t, href, true, beforeBody, beforeProperty); err != nil {
		return err
	}
	if err := cleanup(); err != nil {
		t.Errorf("19h.3 cleanup: %v", err)
		return err
	}
	return nil
}
