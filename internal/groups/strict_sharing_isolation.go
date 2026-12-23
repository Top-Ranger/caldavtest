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

const strictSharingIsolationOverrideID = "20260203T090000Z"

type strictSharingIsolationProfile struct {
	name string
	mode string
}

type strictSharingIsolationMarker struct {
	name  string
	value string
}

type strictSharingIsolationExpectation struct {
	master    string
	required  []strictSharingIsolationMarker
	forbidden []strictSharingIsolationMarker
}

func strictSharingIsolationBody(profile, master, transp, alarm string) []byte {
	uid := "share-19h-8a-" + profile + "@caldavtest.local"
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20260101T000000Z", "DTSTART:20260202T090000Z", "DTEND:20260202T100000Z", "RRULE:FREQ=DAILY;COUNT=3", "SUMMARY:" + master}
	if transp != "" {
		lines = append(lines, "TRANSP:"+transp)
	}
	if alarm != "" {
		lines = append(lines, "BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:"+alarm, "TRIGGER:-PT15M", "END:VALARM")
	}
	lines = append(lines, "END:VEVENT", "BEGIN:VEVENT", "UID:"+uid, "RECURRENCE-ID:"+strictSharingIsolationOverrideID, "DTSTAMP:20260101T000000Z", "DTSTART:20260203T090000Z", "DTEND:20260203T100000Z", "SUMMARY:Shared override")
	if transp != "" {
		lines = append(lines, "TRANSP:"+transp)
	}
	if alarm != "" {
		lines = append(lines, "BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:"+alarm, "TRIGGER:-PT15M", "END:VALARM")
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictSharingIsolationHasProperty(body []byte, marker strictSharingIsolationMarker) bool {
	for _, property := range strictICalProperties(body, marker.name) {
		value := strings.TrimSpace(property.Value)
		if value == marker.value || marker.name == "TRANSP" && strings.EqualFold(value, marker.value) {
			return true
		}
	}
	return false
}

func strictSharingIsolationValidate(t *harness.T, label string, body []byte, expectation strictSharingIsolationExpectation) error {
	required := append([]strictSharingIsolationMarker{{name: "SUMMARY", value: expectation.master}, {name: "SUMMARY", value: "Shared override"}, {name: "RECURRENCE-ID", value: strictSharingIsolationOverrideID}}, expectation.required...)
	for _, marker := range required {
		if !strictSharingIsolationHasProperty(body, marker) {
			t.Errorf("%s missing %s:%s", label, marker.name, marker.value)
			return fmt.Errorf("missing shared or per-user data")
		}
	}
	for _, marker := range expectation.forbidden {
		if strictSharingIsolationHasProperty(body, marker) {
			t.Errorf("%s contained forbidden per-user data %s:%s", label, marker.name, marker.value)
			return fmt.Errorf("forbidden per-user data")
		}
	}
	if count := strictAllowedChangeComponentCount(body, strictAllowedChangeTarget{component: "VEVENT", recurrenceID: strictSharingIsolationOverrideID}); count != 1 {
		t.Errorf("%s shared recurrence override count = %d, want one", label, count)
		return fmt.Errorf("shared recurrence override count differs")
	}
	return nil
}

func strictSharingIsolationGet(ctx context.Context, t *harness.T, cl *client.Client, path, label string, expectation strictSharingIsolationExpectation, optional bool) error {
	response, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" GET", response)
	if optional && (response.Status == http.StatusUnauthorized || response.Status == http.StatusForbidden || response.Status == http.StatusNotFound || response.Status == http.StatusGone) {
		t.Notef("%s direct owner-object access was denied; mount GET and REPORT remain mandatory", label)
		return nil
	}
	if response.Status != http.StatusOK {
		t.Errorf("%s GET returned HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("object GET returned HTTP %d", response.Status)
	}
	return strictSharingIsolationValidate(t, label+" GET", response.Body, expectation)
}

func strictSharingIsolationReport(ctx context.Context, t *harness.T, cl *client.Client, collection, objectPath, label string, expectation strictSharingIsolationExpectation) error {
	response, err := strictSharingRequest(ctx, cl, "REPORT", collection, dav.MultigetBody("calendar-data", []string{objectPath}), "0")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" REPORT", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s REPORT returned HTTP %d, want 207", label, response.Status)
		return fmt.Errorf("multiget returned HTTP %d", response.Status)
	}
	ms, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return err
	}
	responseNode := strictResponse(t, ms, objectPath, label+" REPORT")
	if responseNode == nil || responseNode.Prop() == nil || responseNode.Prop().CalendarData == "" {
		t.Errorf("%s REPORT omitted calendar-data for %s", label, objectPath)
		return fmt.Errorf("multiget omitted calendar-data")
	}
	return strictSharingIsolationValidate(t, label+" REPORT", []byte(responseNode.Prop().CalendarData), expectation)
}

func strictSharingIsolationPut(ctx context.Context, t *harness.T, cl *client.Client, path string, body []byte, label string, wantSuccess bool) error {
	response, err := cl.Do(ctx, client.Request{Method: "PUT", Path: path, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", response)
	if wantSuccess && response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		t.Errorf("%s per-user PUT returned HTTP %d, want 200/201/204", label, response.Status)
		return fmt.Errorf("per-user PUT returned HTTP %d", response.Status)
	}
	if !wantSuccess && (response.Status < 400 || response.Status >= 500) {
		t.Errorf("%s shared-data PUT returned HTTP %d, want a 4xx refusal", label, response.Status)
		return fmt.Errorf("read-only shared write returned HTTP %d", response.Status)
	}
	return nil
}

func strictSharingIsolationPropertyInitial(ctx context.Context, t *harness.T, cl *client.Client, path, label string, property strictSharingPerUserProperty) error {
	value, present, err := strictSharingPerUserRead(ctx, cl, path, property.name)
	if err != nil {
		return err
	}
	if present && value == property.owner {
		t.Errorf("%s leaked owner %s value %q", label, strictSharingPropertyLabel(property.name), value)
		return fmt.Errorf("owner property leaked")
	}
	return nil
}

func strictSharingIsolationPropertyExpect(ctx context.Context, t *harness.T, cl *client.Client, path, label string, property strictSharingPerUserProperty, want string) error {
	value, present, err := strictSharingPerUserRead(ctx, cl, path, property.name)
	if err != nil {
		return err
	}
	if !present || value != want {
		t.Errorf("%s %s = %q present=%v, want %q", label, strictSharingPropertyLabel(property.name), value, present, want)
		return fmt.Errorf("property value differs")
	}
	return nil
}

func strictSharingIsolationAccept(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, uid, profile string) error {
	return strictSharingIsolationAcceptLabel(ctx, t, flow, uid, "19h.8a "+profile+" invite-reply accept")
}

func strictSharingIsolationAcceptLabel(ctx context.Context, t *harness.T, flow *strictSharingNotificationFlow, uid, label string) error {
	response, err := strictSharingRequest(ctx, t.Client2, "POST", flow.env.home, csInviteReplyBody(flow.env.sharee, uid, "/"+flow.calendar, "accept"), "")
	if err != nil {
		return err
	}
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

func strictSharingIsolationProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, profile strictSharingIsolationProfile) error {
	name := "strict-sharing-isolation-" + profile.name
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
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{}, ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	defer func() {
		if flow.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictSharingFlowCleanup(cleanupCtx, t, flow); err != nil {
			t.Errorf("19h.8a %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharee, "Sharee", profile.mode), "19h.8a "+profile.name+" CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("19h.8a %s owner invite omitted the sharee", profile.name)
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
		if err := strictSharingIsolationAccept(ctx, t, flow, invitation.uid, profile.name); err != nil {
			return err
		}
	} else {
		t.Notef("19h.8a %s server uses instant-accepted sharing", profile.name)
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
	properties := strictSharingPerUserProperties()
	for _, property := range properties {
		label := "19h.8a " + profile.name + " owner " + strictSharingPropertyLabel(property.name)
		if err := strictSharingPerUserWriteLabel(ctx, t, t.Client, ownerPath, label, property.name, property.owner); err != nil {
			return err
		}
	}
	ownerBody := strictSharingIsolationBody(profile.name, "Shared master", "TRANSPARENT", "Owner private alarm")
	if err := strictAvailabilityPut(ctx, t, calendar+"/shared.ics", ownerBody, "19h.8a "+profile.name+" owner object"); err != nil {
		return err
	}
	ownerObject := strings.TrimSuffix(ownerPath, "/") + "/shared.ics"
	mountObject := strings.TrimSuffix(mountPath, "/") + "/shared.ics"
	ownerMarkers := []strictSharingIsolationMarker{{name: "TRANSP", value: "TRANSPARENT"}, {name: "DESCRIPTION", value: "Owner private alarm"}}
	shareeMarkers := []strictSharingIsolationMarker{{name: "TRANSP", value: "OPAQUE"}, {name: "DESCRIPTION", value: "Sharee private alarm"}}
	ownerView := strictSharingIsolationExpectation{master: "Shared master", required: ownerMarkers, forbidden: shareeMarkers}
	attackerInitialView := strictSharingIsolationExpectation{master: "Shared master", forbidden: ownerMarkers}
	attackerOwnView := strictSharingIsolationExpectation{master: "Shared master", required: shareeMarkers, forbidden: ownerMarkers}
	if err := strictSharingIsolationGet(ctx, t, t.Client, ownerObject, "19h.8a "+profile.name+" owner initial", ownerView, false); err != nil {
		return err
	}
	for _, property := range properties {
		if err := strictSharingIsolationPropertyInitial(ctx, t, t.Client2, mountPath, "19h.8a "+profile.name+" attacker initial "+strictSharingPropertyLabel(property.name), property); err != nil {
			return err
		}
	}
	if err := strictSharingIsolationGet(ctx, t, t.Client2, mountObject, "19h.8a "+profile.name+" attacker initial mount", attackerInitialView, false); err != nil {
		return err
	}
	if err := strictSharingIsolationGet(ctx, t, t.Client2, ownerObject, "19h.8a "+profile.name+" attacker initial direct", attackerInitialView, true); err != nil {
		return err
	}
	if err := strictSharingIsolationReport(ctx, t, t.Client2, mountPath, mountObject, "19h.8a "+profile.name+" attacker initial", attackerInitialView); err != nil {
		return err
	}
	for _, property := range properties {
		label := "19h.8a " + profile.name + " attacker " + strictSharingPropertyLabel(property.name)
		if err := strictSharingPerUserWriteLabel(ctx, t, t.Client2, mountPath, label, property.name, property.sharee); err != nil {
			return err
		}
	}
	for _, property := range properties {
		if err := strictSharingIsolationPropertyExpect(ctx, t, t.Client, ownerPath, "19h.8a "+profile.name+" owner preserved "+strictSharingPropertyLabel(property.name), property, property.owner); err != nil {
			return err
		}
	}
	attackerBody := strictSharingIsolationBody(profile.name, "Shared master", "OPAQUE", "Sharee private alarm")
	if err := strictSharingIsolationPut(ctx, t, t.Client2, mountObject, attackerBody, "19h.8a "+profile.name+" attacker per-user", true); err != nil {
		return err
	}
	if err := strictSharingIsolationGet(ctx, t, t.Client2, mountObject, "19h.8a "+profile.name+" attacker own mount", attackerOwnView, false); err != nil {
		return err
	}
	if err := strictSharingIsolationReport(ctx, t, t.Client2, mountPath, mountObject, "19h.8a "+profile.name+" attacker own", attackerOwnView); err != nil {
		return err
	}
	if err := strictSharingIsolationGet(ctx, t, t.Client, ownerObject, "19h.8a "+profile.name+" owner preserved", ownerView, false); err != nil {
		return err
	}
	changedBody := strictSharingIsolationBody(profile.name, "Attacker shared master", "OPAQUE", "Sharee private alarm")
	wantSharedWrite := profile.mode == "read-write"
	if err := strictSharingIsolationPut(ctx, t, t.Client2, mountObject, changedBody, "19h.8a "+profile.name+" attacker shared", wantSharedWrite); err != nil {
		return err
	}
	ownerFinalView := ownerView
	attackerFinalView := attackerOwnView
	if wantSharedWrite {
		ownerFinalView.master = "Attacker shared master"
		attackerFinalView.master = "Attacker shared master"
	}
	if err := strictSharingIsolationGet(ctx, t, t.Client, ownerObject, "19h.8a "+profile.name+" owner final", ownerFinalView, false); err != nil {
		return err
	}
	if err := strictSharingIsolationGet(ctx, t, t.Client2, mountObject, "19h.8a "+profile.name+" attacker final", attackerFinalView, false); err != nil {
		return err
	}
	if err := strictSharingFlowCleanup(ctx, t, flow); err != nil {
		t.Errorf("19h.8a %s cleanup: %v", profile.name, err)
		return err
	}
	flow.cleaned = true
	return nil
}

func strictSharingIsolationRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, profile := range []strictSharingIsolationProfile{{name: "attacker-read-only", mode: "read"}, {name: "attacker-read-write", mode: "read-write"}} {
		if err := strictSharingIsolationProfileRun(ctx, t, env, profile); err != nil {
			return err
		}
	}
	return nil
}
