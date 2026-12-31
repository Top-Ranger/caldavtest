package groups

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictSharingNotifyProfile struct {
	name       string
	access     string
	actorOwner bool
	components []string
}

type strictSharingNotifyFixture struct {
	env       *strictSharingNotificationEnvironment
	batch     string
	profile   strictSharingNotifyProfile
	flow      *strictSharingNotificationFlow
	ownerPath string
	mountPath string
	cleaned   bool
}

func strictSharingNotifyProfiles() []strictSharingNotifyProfile {
	return []strictSharingNotifyProfile{
		{name: "read-only", access: "read", actorOwner: true},
		{name: "read-write", access: "read-write", actorOwner: false},
	}
}

func strictSharingNotifyBatch(fixture *strictSharingNotifyFixture) string {
	if fixture.batch != "" {
		return fixture.batch
	}
	return "19h.11"
}

func strictSharingNotifyName() strictSharingPropertyName {
	return strictSharingPropertyName{space: calendarserverNS, local: "notify-changes"}
}

func (fixture *strictSharingNotifyFixture) actorClient(t *harness.T) *client.Client {
	if fixture.profile.actorOwner {
		return t.Client
	}
	return t.Client2
}

func (fixture *strictSharingNotifyFixture) recipientClient(t *harness.T) *client.Client {
	if fixture.profile.actorOwner {
		return t.Client2
	}
	return t.Client
}

func (fixture *strictSharingNotifyFixture) actorCollection() string {
	if fixture.profile.actorOwner {
		return fixture.ownerPath
	}
	return fixture.mountPath
}

func (fixture *strictSharingNotifyFixture) recipientCollection() string {
	if fixture.profile.actorOwner {
		return fixture.mountPath
	}
	return fixture.ownerPath
}

func (fixture *strictSharingNotifyFixture) recipientNotifications() string {
	if fixture.profile.actorOwner {
		return fixture.env.shareeNotifications
	}
	return fixture.env.ownerNotifications
}

func strictSharingNotifyRead(ctx context.Context, cl *client.Client, path string) (bool, bool, error) {
	property, err := strictSharingReadPropertyNode(ctx, cl, path, strictSharingNotifyName(), true)
	if err != nil {
		return false, false, err
	}
	if property == nil {
		return false, true, nil
	}
	if strings.TrimSpace(property.Text) != "" || len(property.Children) != 1 {
		return false, false, fmt.Errorf("notify-changes must contain exactly one true or false child")
	}
	child := property.Children[0]
	if child.Name.Space != calendarserverNS || child.Name.Local != "true" && child.Name.Local != "false" || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
		return false, false, fmt.Errorf("notify-changes contains an invalid value")
	}
	return true, child.Name.Local == "true", nil
}

func strictSharingNotifyExpect(ctx context.Context, t *harness.T, cl *client.Client, path, label string, present, enabled bool) error {
	actualPresent, actualEnabled, err := strictSharingNotifyRead(ctx, cl, path)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	if actualPresent != present || present && actualEnabled != enabled {
		t.Errorf("%s notify-changes present=%v enabled=%v, want present=%v enabled=%v", label, actualPresent, actualEnabled, present, enabled)
		return fmt.Errorf("notify-changes read-back differs")
	}
	return nil
}

func strictSharingNotifyWrite(ctx context.Context, t *harness.T, cl *client.Client, path, label string, present, enabled bool) error {
	beforePresent, beforeEnabled, err := strictSharingNotifyRead(ctx, cl, path)
	if err != nil {
		return err
	}
	name := strictSharingNotifyName()
	property := `<CS:notify-changes xmlns:CS="` + csNS + `"/>`
	body := dav.PropPatchRemoveBody(property)
	if present {
		value := "false"
		if enabled {
			value = "true"
		}
		property = `<CS:notify-changes xmlns:CS="` + csNS + `"><CS:` + value + `/></CS:notify-changes>`
		body = dav.PropPatchSetBody(property)
	}
	response, err := strictSharingRequest(ctx, cl, "PROPPATCH", path, body, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PROPPATCH", response)
	accepted, refused := strictSharingPerUserWriteResponse(t, response, path, name, label)
	afterPresent, afterEnabled, readErr := strictSharingNotifyRead(ctx, cl, path)
	if readErr != nil {
		return readErr
	}
	if refused {
		if beforePresent != afterPresent || beforeEnabled != afterEnabled {
			t.Errorf("%s refused PROPPATCH mutated notify-changes", label)
			return fmt.Errorf("refused notify-changes write mutated state")
		}
		t.Errorf("%s required unprotected notify-changes write was refused", label)
		return fmt.Errorf("notify-changes write was refused")
	}
	if !accepted {
		t.Errorf("%s returned HTTP %d without one successful target propstat", label, response.Status)
		return fmt.Errorf("invalid notify-changes write response")
	}
	if afterPresent != present || present && afterEnabled != enabled {
		t.Errorf("%s read-back present=%v enabled=%v, want present=%v enabled=%v", label, afterPresent, afterEnabled, present, enabled)
		return fmt.Errorf("notify-changes write read-back differs")
	}
	return nil
}

func strictSharingNotifyEstablishAbsent(ctx context.Context, t *harness.T, cl *client.Client, path, label string) error {
	present, _, err := strictSharingNotifyRead(ctx, cl, path)
	if err != nil {
		return err
	}
	if present {
		if err := strictSharingNotifyWrite(ctx, t, cl, path, label+" initial remove", false, false); err != nil {
			return err
		}
	}
	return strictSharingNotifyExpect(ctx, t, cl, path, label+" absent default", false, true)
}

func strictSharingNotifySetup(ctx context.Context, t *harness.T, fixture *strictSharingNotifyFixture) error {
	name := "strict-sharing-notify-" + fixture.profile.name
	components := fixture.profile.components
	if len(components) == 0 {
		components = []string{"VEVENT"}
	}
	calendar, err := strictAvailabilityCalendar(ctx, t, name, components...)
	if err != nil {
		return err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, fixture.env.ownerNotifications)
	if err != nil {
		return err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, fixture.env.shareeNotifications)
	if err != nil {
		return err
	}
	homeBaseline, err := strictSharingHomeBaseline(ctx, t, fixture.env.home)
	if err != nil {
		return err
	}
	flow := &strictSharingNotificationFlow{
		env: fixture.env, calendar: calendar, token: t.Fixtures.Path(name),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{}, ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	fixture.flow = flow
	label := strictSharingNotifyBatch(fixture) + " " + fixture.profile.name
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(fixture.env.sharee, "Sharee", fixture.profile.access), label+" CS:share"); err != nil {
		return err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, fixture.env.sharee)
	if err != nil {
		return err
	}
	if !found {
		t.Errorf("%s owner invite omitted the sharee", label)
		return fmt.Errorf("sharee invite missing")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, fixture.env.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("%s required invitation: %v", label, err)
		return err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingIsolationAcceptLabel(ctx, t, flow, invitation.uid, label+" invite-reply accept"); err != nil {
			return err
		}
	} else {
		t.Notef("%s server uses instant-accepted sharing", label)
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return err
	}
	flow.mount = mount.href
	if err := strictSharingCheckResourceType(t, label+" mount", mount.resourcetype, false, true); err != nil {
		return err
	}
	status, access, found, err := csInviteUserState(ctx, t, calendar, fixture.env.sharee)
	if err != nil {
		return err
	}
	if !found || status != "invite-accepted" || access != fixture.profile.access {
		t.Errorf("%s accepted invite state = status %q access %q found %v, want accepted %s", label, status, access, found, fixture.profile.access)
		return fmt.Errorf("accepted share is unavailable")
	}
	fixture.ownerPath, err = strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return err
	}
	fixture.mountPath, err = strictSharingResolvePath(t.Client2, fixture.env.home, mount.href)
	if err != nil {
		return err
	}
	return nil
}

func strictSharingNotifyCapture(ctx context.Context, t *harness.T, fixture *strictSharingNotifyFixture) (map[string]strictSharingSchedulingNotificationValue, error) {
	return strictSharingSchedulingCaptureNotifications(ctx, fixture.recipientClient(t), fixture.recipientNotifications())
}

func strictSharingNotifyResourceChange(value strictSharingSchedulingNotificationValue) *strictXMLNode {
	if value.body == nil || value.body.Name.Space != calendarserverNS || value.body.Name.Local != "notification" {
		return nil
	}
	changes := strictXMLChildren(value.body, calendarserverNS, "resource-change")
	if len(changes) != 1 || len(strictXMLChildren(value.property, calendarserverNS, "resource-change")) != 1 {
		return nil
	}
	return changes[0]
}

func strictSharingNotifyHrefMatch(cl *client.Client, base, raw string, alternatives []string) bool {
	resolved, err := strictSharingResolvePath(cl, base, raw)
	if err != nil {
		return false
	}
	for _, alternative := range alternatives {
		candidate, err := strictSharingResolvePath(cl, "/", alternative)
		if err == nil && strictHrefPath(resolved) == strictHrefPath(candidate) {
			return true
		}
	}
	return false
}

func strictSharingNotifyMatch(cl *client.Client, notificationCollection string, before, after map[string]strictSharingSchedulingNotificationValue, operation string, objectPaths, collectionPaths []string) []string {
	matched := map[string]bool{}
loop:
	for href, value := range after {
		if previous, ok := before[href]; ok && strictNotificationXMLEqual(previous.body, value.body) {
			continue
		}
		change := strictSharingNotifyResourceChange(value)
		if change == nil {
			continue
		}
		for _, child := range change.Children {
			if child.Name.Space != calendarserverNS {
				continue
			}
			switch child.Name.Local {
			case "created", "updated", "deleted":
				if operation != "any" && child.Name.Local != operation {
					continue
				}
				for _, hrefNode := range strictXMLChildren(child, davNamespace, "href") {
					if strictSharingNotifyHrefMatch(cl, notificationCollection, strictXMLText(hrefNode), objectPaths) {
						matched[href] = true
						continue loop
					}
				}
			case "collection-changes":
				collectionMatched := false
				for _, hrefNode := range strictXMLChildren(child, davNamespace, "href") {
					if strictSharingNotifyHrefMatch(cl, notificationCollection, strictXMLText(hrefNode), collectionPaths) {
						collectionMatched = true
						break
					}
				}
				if !collectionMatched {
					continue
				}
				if operation == "any" {
					matched[href] = true
					continue loop
				}
				for _, count := range strictXMLChildren(child, calendarserverNS, "child-"+operation) {
					value, err := strconv.Atoi(strings.TrimSpace(strictXMLText(count)))
					if err == nil && value > 0 {
						matched[href] = true
						continue loop
					}
				}
			}
		}
	}
	hrefs := make([]string, 0, len(matched))
	for href := range matched {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	return hrefs
}

func strictSharingNotifyOperate(ctx context.Context, t *harness.T, fixture *strictSharingNotifyFixture, operation, stage string, wantNotification bool) error {
	label := "19h.11 " + fixture.profile.name + " " + stage + " " + operation
	name := stage + ".ics"
	actorPath := strictSharingReadonlyPath(fixture.actorCollection(), name)
	recipientPath := strictSharingReadonlyPath(fixture.recipientCollection(), name)
	input := strictSharingDataSimple(fixture.flow.token+"-"+stage, stage+" "+operation)
	body := strictSharingDataBody(input)
	actor := fixture.actorClient(t)
	recipient := fixture.recipientClient(t)
	if operation == "created" {
		if err := strictNotificationAbsent(ctx, actor, actorPath); err != nil {
			t.Errorf("%s actor preflight: %v", label, err)
			return err
		}
		if err := strictNotificationAbsent(ctx, recipient, recipientPath); err != nil {
			t.Errorf("%s recipient preflight: %v", label, err)
			return err
		}
		if fixture.profile.actorOwner {
			t.Fixtures.Track(strings.TrimPrefix(actorPath, "/"))
		} else {
			fixture.flow.attempted = append(fixture.flow.attempted, actorPath)
		}
	}
	before, err := strictSharingNotifyCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	switch operation {
	case "created", "updated":
		response, err := actor.Do(ctx, client.Request{Method: "PUT", Path: actorPath, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" PUT", response)
		valid := response.Status == http.StatusOK || response.Status == http.StatusNoContent
		if operation == "created" {
			valid = response.Status == http.StatusCreated
		}
		if !valid {
			t.Errorf("%s PUT returned HTTP %d", label, response.Status)
			return fmt.Errorf("shared object mutation failed")
		}
		for _, readback := range []struct {
			cl   *client.Client
			path string
		}{{actor, actorPath}, {recipient, recipientPath}} {
			stored, err := strictSharingCalendarGet(ctx, t, readback.cl, readback.path, label+" read-back")
			if err != nil {
				return err
			}
			if err := strictSharingDataValidateView(t, label+" read-back", stored, input, strictSharingDataView{}); err != nil {
				return err
			}
		}
	case "deleted":
		response, err := actor.Do(ctx, client.Request{Method: "DELETE", Path: actorPath, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" DELETE", response)
		if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
			t.Errorf("%s DELETE returned HTTP %d", label, response.Status)
			return fmt.Errorf("shared object delete failed")
		}
		if err := strictNotificationAbsent(ctx, actor, actorPath); err != nil {
			t.Errorf("%s actor absence: %v", label, err)
			return err
		}
		if err := strictNotificationAbsent(ctx, recipient, recipientPath); err != nil {
			t.Errorf("%s recipient absence: %v", label, err)
			return err
		}
	default:
		return fmt.Errorf("unknown notification operation %q", operation)
	}
	after, err := strictSharingNotifyCapture(ctx, t, fixture)
	if err != nil {
		return err
	}
	matchOperation := operation
	if !wantNotification {
		matchOperation = "any"
	}
	matches := strictSharingNotifyMatch(fixture.recipientClient(t), fixture.recipientNotifications(), before, after, matchOperation, []string{actorPath, recipientPath}, []string{fixture.actorCollection(), fixture.recipientCollection()})
	owned := fixture.flow.ownerOwned
	baseline := fixture.flow.ownerBaseline
	if fixture.profile.actorOwner {
		owned = fixture.flow.shareeOwned
		baseline = fixture.flow.shareeBaseline
	}
	for _, href := range matches {
		if !baseline[href] {
			owned[href] = true
		}
	}
	matched := len(matches) != 0
	if wantNotification && !matched {
		t.Errorf("%s did not generate a matching resource-change notification", label)
		return fmt.Errorf("enabled resource-change notification missing")
	}
	if !wantNotification && matched {
		t.Errorf("%s generated a resource-change notification while disabled", label)
		return fmt.Errorf("disabled resource-change notification was generated")
	}
	return nil
}

func strictSharingNotifyCleanup(ctx context.Context, t *harness.T, fixture *strictSharingNotifyFixture) error {
	return strictSharingNotifyCleanupStages(ctx, t, fixture, []string{"enabled", "disabled", "reenabled"})
}

func strictSharingNotifyCleanupStages(ctx context.Context, t *harness.T, fixture *strictSharingNotifyFixture, stages []string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	record(strictSharingFlowCleanup(ctx, t, fixture.flow))
	if fixture.ownerPath == "" || fixture.mountPath == "" {
		return first
	}
	objectPaths := []string{}
	for _, stage := range stages {
		objectPaths = append(objectPaths,
			strictSharingReadonlyPath(fixture.actorCollection(), stage+".ics"),
			strictSharingReadonlyPath(fixture.recipientCollection(), stage+".ics"),
		)
	}
	collectionPaths := []string{fixture.actorCollection(), fixture.recipientCollection()}
	for _, target := range []struct {
		cl         *client.Client
		collection string
		baseline   map[string]bool
	}{
		{cl: t.Client, collection: fixture.env.ownerNotifications, baseline: fixture.flow.ownerBaseline},
		{cl: t.Client2, collection: fixture.env.shareeNotifications, baseline: fixture.flow.shareeBaseline},
	} {
		state, err := strictSharingSchedulingCaptureNotifications(ctx, target.cl, target.collection)
		if err != nil {
			record(err)
			continue
		}
		matches := strictSharingNotifyMatch(target.cl, target.collection, map[string]strictSharingSchedulingNotificationValue{}, state, "any", objectPaths, collectionPaths)
		for _, href := range matches {
			if target.baseline[href] {
				continue
			}
			record(strictSharingDeleteVerified(ctx, target.cl, href, strictSharingNotifyBatch(fixture)+" "+fixture.profile.name+" residual resource-change "+href))
		}
	}
	return first
}

func strictSharingNotifyProfileRun(ctx context.Context, t *harness.T, env *strictSharingNotificationEnvironment, profile strictSharingNotifyProfile) error {
	fixture := &strictSharingNotifyFixture{env: env, profile: profile}
	defer func() {
		if fixture.cleaned || fixture.flow == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictSharingNotifyCleanup(cleanupCtx, t, fixture); err != nil {
			t.Errorf("19h.11 %s deferred cleanup: %v", profile.name, err)
		}
	}()
	if err := strictSharingNotifySetup(ctx, t, fixture); err != nil {
		return err
	}
	actor := fixture.actorClient(t)
	recipient := fixture.recipientClient(t)
	actorPath := fixture.actorCollection()
	recipientPath := fixture.recipientCollection()
	label := "19h.11 " + profile.name
	if err := strictSharingNotifyEstablishAbsent(ctx, t, actor, actorPath, label+" actor"); err != nil {
		return err
	}
	if err := strictSharingNotifyEstablishAbsent(ctx, t, recipient, recipientPath, label+" recipient"); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, actor, actorPath, label+" actor disable", true, false); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, recipient, recipientPath, label+" recipient independent absent", false, true); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, recipient, recipientPath, label+" recipient enable", true, true); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, actor, actorPath, label+" actor remains disabled", true, false); err != nil {
		return err
	}
	for _, operation := range []string{"created", "updated", "deleted"} {
		if err := strictSharingNotifyOperate(ctx, t, fixture, operation, "enabled", true); err != nil {
			return err
		}
	}
	if err := strictSharingNotifyWrite(ctx, t, actor, actorPath, label+" actor enable", true, true); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, recipient, recipientPath, label+" recipient disable", true, false); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, actor, actorPath, label+" actor remains enabled", true, true); err != nil {
		return err
	}
	for _, operation := range []string{"created", "updated", "deleted"} {
		if err := strictSharingNotifyOperate(ctx, t, fixture, operation, "disabled", false); err != nil {
			return err
		}
	}
	if err := strictSharingNotifyWrite(ctx, t, actor, actorPath, label+" actor disable again", true, false); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, recipient, recipientPath, label+" recipient re-enable", true, true); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, actor, actorPath, label+" actor independent again", true, false); err != nil {
		return err
	}
	if err := strictSharingNotifyOperate(ctx, t, fixture, "created", "reenabled", true); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, recipient, recipientPath, label+" recipient remove", false, false); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, actor, actorPath, label+" actor preserved by remove", true, false); err != nil {
		return err
	}
	if err := strictSharingNotifyOperate(ctx, t, fixture, "updated", "reenabled", true); err != nil {
		return err
	}
	if err := strictSharingNotifyWrite(ctx, t, actor, actorPath, label+" actor remove", false, false); err != nil {
		return err
	}
	if err := strictSharingNotifyExpect(ctx, t, recipient, recipientPath, label+" recipient remains absent", false, true); err != nil {
		return err
	}
	if err := strictSharingNotifyCleanup(ctx, t, fixture); err != nil {
		t.Errorf("%s cleanup: %v", label, err)
		return err
	}
	fixture.flow.cleaned = true
	fixture.cleaned = true
	return nil
}

func strictSharingNotifyRun(ctx context.Context, t *harness.T) error {
	env, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	for _, profile := range strictSharingNotifyProfiles() {
		if err := strictSharingNotifyProfileRun(ctx, t, env, profile); err != nil {
			return err
		}
	}
	return nil
}
