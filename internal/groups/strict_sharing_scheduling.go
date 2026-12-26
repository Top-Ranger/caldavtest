package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictSharingSchedulingEnvironment struct {
	sharing         *strictSharingNotificationEnvironment
	ownerClient     *client.Client
	shareeClient    *client.Client
	inbox           string
	originalDefault strictDefaultCalendarState
}

type strictSharingSchedulingCleanup struct {
	flow            *strictSharingNotificationFlow
	ownedCalendars  []string
	inbox           string
	originalDefault strictDefaultCalendarState
	defaultDirty    bool
	cleaned         bool
}

type strictSharingSchedulingMount struct {
	ownerPath  string
	mountPath  string
	properties *strictSharingMountProperties
}

type strictSharingSchedulingCollection struct {
	label string
	cl    *client.Client
	path  string
}

type strictSharingSchedulingNotificationValue struct {
	body     *strictXMLNode
	property *strictXMLNode
}

type strictSharingSchedulingState struct {
	collections         map[string]map[string]bool
	ownerNotifications  map[string]strictSharingSchedulingNotificationValue
	shareeNotifications map[string]strictSharingSchedulingNotificationValue
}

type strictSharingSchedulingPatchOutcome struct {
	success  bool
	rejected bool
}

func strictSharingSchedulingBody(uid, organizer, summary string) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20260101T000000Z", "DTSTART:20260202T090000Z", "DTEND:20260202T100000Z"}
	if organizer != "" {
		lines = append(lines, "ORGANIZER:"+organizer)
	}
	lines = append(lines, "SUMMARY:"+summary, "END:VEVENT", "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictSharingSchedulingDefaultRead(ctx context.Context, cl *client.Client, inbox string) (strictDefaultCalendarState, bool, error) {
	state := strictDefaultCalendarState{}
	path, err := strictSharingResolvePath(cl, "/", inbox)
	if err != nil {
		return state, false, err
	}
	response, err := strictSharingRequest(ctx, cl, "PROPFIND", path, dav.PropfindBody(false, `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), "0")
	if err != nil {
		return state, false, err
	}
	if response.Status == http.StatusNotFound || response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return state, false, nil
	}
	if response.Status != http.StatusMultiStatus {
		return state, false, fmt.Errorf("default-calendar PROPFIND returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return state, false, err
	}
	responseNode := strictXMLResponse(root, path)
	if responseNode == nil {
		return state, false, fmt.Errorf("default-calendar PROPFIND omitted %s", path)
	}
	found := 0
	for _, propstat := range strictXMLChildren(responseNode, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		property := strictXMLFirst(prop, caldavNamespace, strictDefaultCalendarProperty)
		if property == nil {
			continue
		}
		found++
		code, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if statusErr != nil {
			return state, false, statusErr
		}
		switch code {
		case http.StatusOK:
			state.Present = true
			hrefs := strictXMLChildren(property, davNamespace, "href")
			if len(hrefs) > 1 {
				return state, false, fmt.Errorf("default-calendar property contains %d hrefs", len(hrefs))
			}
			if len(hrefs) == 1 {
				state.Href = strings.TrimSpace(strictXMLText(hrefs[0]))
				if state.Href == "" {
					return state, false, fmt.Errorf("default-calendar property contains an empty href")
				}
			}
		case http.StatusNotFound:
			state.Present = false
			state.Href = ""
		default:
			return state, false, fmt.Errorf("default-calendar property returned HTTP %d", code)
		}
	}
	if found == 0 {
		return state, false, nil
	}
	if found != 1 {
		return state, false, fmt.Errorf("default-calendar property has %d propstats", found)
	}
	return state, true, nil
}

func strictSharingSchedulingDefaultWrite(ctx context.Context, cl *client.Client, inbox string, state strictDefaultCalendarState) (*client.Response, error) {
	property := `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
	body := dav.PropPatchRemoveBody(property)
	if state.Present {
		property = `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		if state.Href != "" {
			property = `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + xmlEsc(state.Href) + `</D:href></C:schedule-default-calendar-URL>`
		}
		body = dav.PropPatchSetBody(property)
	}
	return strictSharingRequest(ctx, cl, "PROPPATCH", inbox, body, "")
}

func strictSharingSchedulingDefaultOutcome(t *harness.T, label, inbox string, response *client.Response) strictSharingSchedulingPatchOutcome {
	outcome := strictSharingSchedulingPatchOutcome{}
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status < 500 {
		outcome.rejected = true
		return outcome
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want a 4xx rejection or 207 property result", label, response.Status)
		return outcome
	}
	ms, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus: %v", label, err)
		return outcome
	}
	responseNode := strictResponse(t, ms, inbox, label)
	if responseNode == nil {
		return outcome
	}
	propstat := strictPropstat(responseNode, caldavNamespace, strictDefaultCalendarProperty)
	if propstat == nil {
		t.Errorf("%s omitted the default-calendar propstat", label)
		return outcome
	}
	code, err := dav.StatusCode(propstat.Status)
	if err != nil {
		t.Errorf("%s returned invalid propstat status %q", label, propstat.Status)
		return outcome
	}
	t.Notef("%s default-calendar propstat returned HTTP %d", label, code)
	successfulOther := false
	failingOther := false
	for index := range responseNode.Propstats {
		candidate := &responseNode.Propstats[index]
		if candidate == propstat {
			continue
		}
		otherCode, otherErr := dav.StatusCode(candidate.Status)
		if otherErr != nil {
			failingOther = true
		} else if otherCode >= 200 && otherCode < 300 {
			successfulOther = true
		} else {
			failingOther = true
		}
	}
	if code >= 200 && code < 300 {
		if failingOther {
			t.Errorf("%s contains a mixture of successful and failing propstats", label)
			return outcome
		}
		outcome.success = true
		return outcome
	}
	if code >= 400 && code < 500 {
		if successfulOther {
			t.Errorf("%s rejection contains a successful propstat", label)
			return outcome
		}
		outcome.rejected = true
		return outcome
	}
	t.Errorf("%s default-calendar propstat returned HTTP %d", label, code)
	return outcome
}

func strictSharingSchedulingDefaultExpect(ctx context.Context, t *harness.T, cl *client.Client, inbox, label string, want strictDefaultCalendarState) (strictDefaultCalendarState, bool) {
	got, supported, err := strictSharingSchedulingDefaultRead(ctx, cl, inbox)
	if err != nil {
		t.Errorf("%s read-back: %v", label, err)
		return got, false
	}
	if !supported {
		t.Errorf("%s read-back omitted the default-calendar property", label)
		return got, false
	}
	if !strictDefaultCalendarSameState(got, want) {
		t.Errorf("%s default-calendar state = %+v, want %+v", label, got, want)
		return got, false
	}
	return got, true
}

func strictSharingSchedulingMembers(ctx context.Context, cl *client.Client, collection string) (map[string]bool, error) {
	path, err := strictSharingResolvePath(cl, "/", collection)
	if err != nil {
		return nil, err
	}
	root, err := strictSharingPropfindRoot(ctx, cl, path, dav.PropfindBody(false, "<D:resourcetype/>"), "1")
	if err != nil {
		return nil, err
	}
	members := map[string]bool{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if href == "" {
			return nil, fmt.Errorf("collection %s returned an empty href", path)
		}
		candidate, resolveErr := strictSharingResolvePath(cl, path, href)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if strictHrefPath(candidate) == strictHrefPath(path) {
			continue
		}
		if members[candidate] {
			return nil, fmt.Errorf("collection %s returned duplicate href %s", path, candidate)
		}
		members[candidate] = true
	}
	return members, nil
}

func strictSharingSchedulingCaptureNotifications(ctx context.Context, cl *client.Client, collection string) (map[string]strictSharingSchedulingNotificationValue, error) {
	resources, err := strictSharingNotificationResources(ctx, cl, collection)
	if err != nil {
		return nil, err
	}
	state := map[string]strictSharingSchedulingNotificationValue{}
	for _, resource := range resources {
		response, requestErr := strictSharingRequest(ctx, cl, "GET", resource.href, nil, "")
		if requestErr != nil {
			return nil, requestErr
		}
		if response.Status != http.StatusOK {
			return nil, fmt.Errorf("notification %s GET returned HTTP %d", resource.href, response.Status)
		}
		body, parseErr := strictParseXML(response.Body)
		if parseErr != nil {
			return nil, parseErr
		}
		state[resource.href] = strictSharingSchedulingNotificationValue{body: body, property: resource.property}
	}
	return state, nil
}

func strictSharingSchedulingNotificationsEqual(a, b map[string]strictSharingSchedulingNotificationValue) bool {
	if len(a) != len(b) {
		return false
	}
	for href, before := range a {
		after, ok := b[href]
		if !ok || !strictNotificationXMLEqual(before.body, after.body) || !strictNotificationXMLEqual(before.property, after.property) {
			return false
		}
	}
	return true
}

func strictSharingSchedulingCaptureState(ctx context.Context, env *strictSharingSchedulingEnvironment, collections []strictSharingSchedulingCollection) (strictSharingSchedulingState, error) {
	state := strictSharingSchedulingState{collections: map[string]map[string]bool{}}
	for _, collection := range collections {
		members, err := strictSharingSchedulingMembers(ctx, collection.cl, collection.path)
		if err != nil {
			return state, fmt.Errorf("%s members: %w", collection.label, err)
		}
		state.collections[collection.label] = members
	}
	owner, err := strictSharingSchedulingCaptureNotifications(ctx, env.ownerClient, env.sharing.ownerNotifications)
	if err != nil {
		return state, err
	}
	sharee, err := strictSharingSchedulingCaptureNotifications(ctx, env.shareeClient, env.sharing.shareeNotifications)
	if err != nil {
		return state, err
	}
	state.ownerNotifications = owner
	state.shareeNotifications = sharee
	return state, nil
}

func strictSharingSchedulingExpectState(t *harness.T, label string, before, after strictSharingSchedulingState) {
	for name, members := range before.collections {
		if !strictNotificationMembersEqual(members, after.collections[name]) {
			t.Errorf("%s changed %s namespace members", label, name)
		}
	}
	if !strictSharingSchedulingNotificationsEqual(before.ownerNotifications, after.ownerNotifications) {
		t.Errorf("%s changed owner scheduling notifications", label)
	}
	if !strictSharingSchedulingNotificationsEqual(before.shareeNotifications, after.shareeNotifications) {
		t.Errorf("%s changed sharee scheduling notifications", label)
	}
}

func strictSharingSchedulingReadObject(ctx context.Context, t *harness.T, cl *client.Client, path, label string) ([]byte, error) {
	response, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return response.Body, nil
}

func strictSharingSchedulingExpectObject(ctx context.Context, t *harness.T, cl *client.Client, path, label string, want []byte) bool {
	body, err := strictSharingSchedulingReadObject(ctx, t, cl, path, label)
	if err != nil {
		return false
	}
	if !ical.EqualUnordered(body, want) {
		t.Errorf("%s changed the calendar object", label)
		return false
	}
	return true
}

func strictSharingSchedulingExpectAbsent(ctx context.Context, t *harness.T, cl *client.Client, path, label string) bool {
	if err := strictNotificationAbsent(ctx, cl, path); err != nil {
		t.Errorf("%s: %v", label, err)
		return false
	}
	return true
}

func strictSharingSchedulingRejected(t *harness.T, label string, response *client.Response) bool {
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status < 500 {
		return true
	}
	t.Errorf("%s returned HTTP %d, want a 4xx rejection", label, response.Status)
	return false
}

func strictSharingSchedulingSetup(ctx context.Context, t *harness.T, env *strictSharingSchedulingEnvironment, cleanup *strictSharingSchedulingCleanup, profile string) (*strictSharingSchedulingMount, error) {
	name := "strict-sharing-scheduling-" + profile
	calendar, err := strictAvailabilityCalendar(ctx, t, name, "VEVENT")
	if err != nil {
		return nil, err
	}
	if err := strictSharingCalendarAllowed(ctx, t, calendar); err != nil {
		return nil, err
	}
	ownerResources, err := strictSharingNotificationResources(ctx, t.Client, env.sharing.ownerNotifications)
	if err != nil {
		return nil, err
	}
	shareeResources, err := strictSharingNotificationResources(ctx, t.Client2, env.sharing.shareeNotifications)
	if err != nil {
		return nil, err
	}
	homeBaseline, err := strictSharingHomeBaseline(ctx, t, env.sharing.home)
	if err != nil {
		return nil, err
	}
	flow := &strictSharingNotificationFlow{
		env: env.sharing, calendar: calendar, token: t.Fixtures.Path(name),
		ownerBaseline: strictSharingNotificationBaseline(ownerResources), shareeBaseline: strictSharingNotificationBaseline(shareeResources),
		ownerSeen: map[string]string{}, shareeSeen: map[string]string{}, ownerOwned: map[string]bool{}, shareeOwned: map[string]bool{},
	}
	cleanup.flow = flow
	label := "19h.9a " + profile
	if err := strictSharingPostOwner(ctx, t, calendar, csShareBody(env.sharing.sharee, "Sharee", "read-write"), label+" CS:share"); err != nil {
		return nil, err
	}
	initialStatus, _, found, err := csInviteUserState(ctx, t, calendar, env.sharing.sharee)
	if err != nil {
		return nil, err
	}
	if !found {
		t.Errorf("%s owner invite omitted the sharee", label)
		return nil, fmt.Errorf("sharee invite missing")
	}
	if initialStatus != "invite-noresponse" && initialStatus != "invite-accepted" {
		return nil, sharingUnsupported("accepted sharee mount is unavailable for initial status " + initialStatus)
	}
	invitation, _, err := strictSharingFindNotification(ctx, t.Client2, env.sharing.shareeNotifications, "invite-notification", initialStatus, flow.token, flow.shareeSeen, flow.shareeOwned)
	if err != nil {
		t.Errorf("%s required invitation: %v", label, err)
		return nil, err
	}
	if initialStatus == "invite-noresponse" {
		if err := strictSharingIsolationAcceptLabel(ctx, t, flow, invitation.uid, label+" invite-reply accept"); err != nil {
			return nil, err
		}
	} else {
		t.Notef("%s server uses instant-accepted sharing", label)
	}
	mount, err := strictSharingDiscoverMount(ctx, t, flow, homeBaseline)
	if err != nil {
		return nil, err
	}
	flow.mount = mount.href
	if err := strictSharingCheckResourceType(t, label+" mount", mount.resourcetype, false, true); err != nil {
		return nil, err
	}
	status, access, found, err := csInviteUserState(ctx, t, calendar, env.sharing.sharee)
	if err != nil {
		return nil, err
	}
	if !found || status != "invite-accepted" || access != "read-write" {
		t.Errorf("%s accepted invite state = status %q access %q found %v, want accepted read-write", label, status, access, found)
		return nil, fmt.Errorf("read-write accepted share is unavailable")
	}
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+calendar)
	if err != nil {
		return nil, err
	}
	mountPath, err := strictSharingResolvePath(t.Client2, env.sharing.home, mount.href)
	if err != nil {
		return nil, err
	}
	return &strictSharingSchedulingMount{ownerPath: ownerPath, mountPath: mountPath, properties: mount}, nil
}

func strictSharingSchedulingOwnerAddresses(ctx context.Context, t *harness.T, mount *strictSharingSchedulingMount) ([]string, error) {
	label := "19h.9a wrong-organizer DAV:owner"
	if mount.properties.owner == nil {
		t.Errorf("%s is absent", label)
		return nil, fmt.Errorf("shared calendar owner is absent")
	}
	hrefs := strictXMLChildren(mount.properties.owner, davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		t.Errorf("%s contains %d hrefs, want one nonempty href", label, len(hrefs))
		return nil, fmt.Errorf("shared calendar owner is invalid")
	}
	rawOwner := strings.TrimSpace(strictXMLText(hrefs[0]))
	ownerPath, err := strictSharingResolvePath(t.Client2, mount.mountPath, rawOwner)
	if err != nil {
		t.Errorf("%s is invalid: %v", label, err)
		return nil, err
	}
	ownPath, err := strictSharingResolvePath(t.Client, "/", ownPrincipal(t))
	if err != nil {
		return nil, err
	}
	if strictHrefPath(ownerPath) != strictHrefPath(ownPath) {
		t.Errorf("%s = %q, want owner principal %q", label, ownerPath, ownPath)
		return nil, fmt.Errorf("shared calendar owner differs")
	}
	root, err := strictSharingPropfindRoot(ctx, t.Client, ownPath, dav.PropfindBody(false, `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), "0")
	if err != nil {
		return nil, err
	}
	response := strictXMLResponse(root, ownPath)
	if response == nil {
		return nil, fmt.Errorf("owner address PROPFIND omitted %s", ownPath)
	}
	property := strictXMLProperty(response, caldavNamespace, "calendar-user-address-set", 200)
	if property == nil {
		return nil, sharingUnsupported("owner calendar-user-address-set is unavailable")
	}
	var addresses []string
	for _, href := range strictXMLChildren(property, davNamespace, "href") {
		if value := strings.TrimSpace(strictXMLText(href)); value != "" {
			addresses = append(addresses, value)
		}
	}
	if len(addresses) == 0 {
		return nil, sharingUnsupported("owner calendar-user-address-set is empty")
	}
	return addresses, nil
}

func strictSharingSchedulingCreateOwnedCalendar(ctx context.Context, t *harness.T, env *strictSharingSchedulingEnvironment, cleanup *strictSharingSchedulingCleanup, name string) (string, error) {
	path := fixtures.JoinPath(env.sharing.home, t.Fixtures.Path(name))
	path, err := strictSharingResolvePath(t.Client2, "/", path)
	if err != nil {
		return "", err
	}
	label := "19h.9a " + name
	if err := strictNotificationAbsent(ctx, t.Client2, path); err != nil {
		t.Errorf("%s preflight: %v", label, err)
		return "", err
	}
	cleanup.ownedCalendars = append(cleanup.ownedCalendars, path)
	response, err := t.Client2.Do(ctx, client.Request{Method: "MKCALENDAR", Path: path, Body: dav.MkcalendarBody(name, "VEVENT"), NoRedirect: true})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, label+" MKCALENDAR", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusUnsupportedMediaType || response.Status == http.StatusNotImplemented {
		return "", fmt.Errorf("%s MKCALENDAR returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("%s MKCALENDAR returned HTTP %d, want 201", label, response.Status)
		return "", fmt.Errorf("owned calendar fixture returned HTTP %d", response.Status)
	}
	root, err := strictSharingPropfindRoot(ctx, t.Client2, path, dav.PropfindBody(false, "<D:resourcetype/>"), "0")
	if err != nil {
		return "", err
	}
	responseNode := strictXMLResponse(root, path)
	if responseNode == nil {
		return "", fmt.Errorf("owned calendar PROPFIND omitted %s", path)
	}
	if err := strictSharingCheckResourceType(t, label+" owned calendar", strictXMLProperty(responseNode, davNamespace, "resourcetype", 200), false, false); err != nil {
		return "", err
	}
	return path, nil
}

func strictSharingSchedulingPut(ctx context.Context, t *harness.T, cleanup *strictSharingSchedulingCleanup, path string, body []byte, label string) (*client.Response, error) {
	path, err := strictSharingResolvePath(t.Client2, "/", path)
	if err != nil {
		return nil, err
	}
	if err := strictNotificationAbsent(ctx, t.Client2, path); err != nil {
		t.Errorf("%s preflight: %v", label, err)
		return nil, err
	}
	cleanup.flow.attempted = append(cleanup.flow.attempted, path)
	response, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: path, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}

func strictSharingSchedulingMove(ctx context.Context, t *harness.T, cleanup *strictSharingSchedulingCleanup, source, destination, label string) (*client.Response, error) {
	source, err := strictSharingResolvePath(t.Client2, "/", source)
	if err != nil {
		return nil, err
	}
	destination, err = strictSharingResolvePath(t.Client2, "/", destination)
	if err != nil {
		return nil, err
	}
	if err := strictNotificationAbsent(ctx, t.Client2, destination); err != nil {
		t.Errorf("%s destination preflight: %v", label, err)
		return nil, err
	}
	cleanup.flow.attempted = append(cleanup.flow.attempted, destination)
	destinationURL := strings.TrimSuffix(t.Client2.Root(), "/") + "/" + strings.TrimPrefix(destination, "/")
	response, err := t.Client2.Do(ctx, client.Request{Method: "MOVE", Path: source, Headers: map[string]string{"Destination": destinationURL, "Overwrite": "F"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}

func strictSharingSchedulingControlPut(ctx context.Context, t *harness.T, cleanup *strictSharingSchedulingCleanup, path string, body []byte, label string) error {
	response, err := strictSharingSchedulingPut(ctx, t, cleanup, path, body, label)
	if err != nil {
		return err
	}
	if response.Status == http.StatusCreated {
		return nil
	}
	if err := strictNotificationAbsent(ctx, t.Client2, path); err != nil {
		t.Errorf("%s control changed state despite HTTP %d: %v", label, response.Status, err)
		return fmt.Errorf("refused control created an object")
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusConflict || response.Status == http.StatusUnsupportedMediaType {
		return sharingUnsupported(label + " control was refused")
	}
	t.Errorf("%s returned HTTP %d, want 201", label, response.Status)
	return fmt.Errorf("valid sharee control returned HTTP %d", response.Status)
}

func strictSharingSchedulingDeleteOwned(ctx context.Context, t *harness.T, cleanup *strictSharingSchedulingCleanup) error {
	var first error
	var remaining []string
	for index := len(cleanup.ownedCalendars) - 1; index >= 0; index-- {
		path := cleanup.ownedCalendars[index]
		if err := strictSharingDeleteVerified(ctx, t.Client2, path, "19h.9a owned calendar "+path); err != nil {
			if first == nil {
				first = err
			}
			remaining = append(remaining, path)
		}
	}
	cleanup.ownedCalendars = remaining
	return first
}

func strictSharingSchedulingCleanupRun(ctx context.Context, t *harness.T, cleanup *strictSharingSchedulingCleanup) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	if cleanup.defaultDirty {
		response, err := strictSharingSchedulingDefaultWrite(ctx, t.Client2, cleanup.inbox, cleanup.originalDefault)
		if err != nil {
			record(err)
		} else {
			outcome := strictSharingSchedulingDefaultOutcome(t, "19h.9a default-calendar restoration", cleanup.inbox, response)
			if !outcome.success {
				record(fmt.Errorf("default-calendar restoration was not successful"))
			} else if _, ok := strictSharingSchedulingDefaultExpect(ctx, t, t.Client2, cleanup.inbox, "19h.9a default-calendar restoration", cleanup.originalDefault); ok {
				cleanup.defaultDirty = false
			}
		}
	}
	record(strictSharingSchedulingDeleteOwned(ctx, t, cleanup))
	if cleanup.flow != nil {
		err := strictSharingFlowCleanup(ctx, t, cleanup.flow)
		record(err)
		if err == nil {
			cleanup.flow.cleaned = true
		}
	}
	if first == nil {
		cleanup.cleaned = true
	}
	return first
}

func strictSharingSchedulingCollections(t *harness.T, env *strictSharingSchedulingEnvironment, mount *strictSharingSchedulingMount, extra ...strictSharingSchedulingCollection) []strictSharingSchedulingCollection {
	collections := []strictSharingSchedulingCollection{
		{label: "owner calendar", cl: t.Client, path: mount.ownerPath},
		{label: "shared mount", cl: t.Client2, path: mount.mountPath},
		{label: "sharee home", cl: t.Client2, path: env.sharing.home},
	}
	return append(collections, extra...)
}

func strictSharingSchedulingWrongOrganizer(ctx context.Context, t *harness.T, env *strictSharingSchedulingEnvironment, cleanup *strictSharingSchedulingCleanup, mount *strictSharingSchedulingMount) error {
	label := "19h.9a wrong-organizer"
	addresses, err := strictSharingSchedulingOwnerAddresses(ctx, t, mount)
	if err != nil {
		return err
	}
	controlPath := strings.TrimSuffix(mount.mountPath, "/") + "/control.ics"
	controlBody := strictSharingSchedulingBody(cleanup.flow.token+"-control", addresses[0], "Owner organizer control")
	if err := strictSharingSchedulingControlPut(ctx, t, cleanup, controlPath, controlBody, label+" valid control PUT"); err != nil {
		return err
	}
	ownerControlPath := strings.TrimSuffix(mount.ownerPath, "/") + "/control.ics"
	strictSharingSchedulingExpectObject(ctx, t, t.Client2, controlPath, label+" control sharee read-back", controlBody)
	strictSharingSchedulingExpectObject(ctx, t, t.Client, ownerControlPath, label+" control owner read-back", controlBody)
	before, err := strictSharingSchedulingCaptureState(ctx, env, strictSharingSchedulingCollections(t, env, mount))
	if err != nil {
		return err
	}
	wrongAddress := "mailto:" + cleanup.flow.token + "-wrong@invalid.example"
	for _, address := range addresses {
		if strings.EqualFold(address, wrongAddress) {
			return fmt.Errorf("wrong organizer collides with an owner address")
		}
	}
	wrongPath := strings.TrimSuffix(mount.mountPath, "/") + "/wrong.ics"
	wrongBody := strictSharingSchedulingBody(cleanup.flow.token+"-wrong", wrongAddress, "Wrong organizer")
	response, err := strictSharingSchedulingPut(ctx, t, cleanup, wrongPath, wrongBody, label+" PUT")
	if err != nil {
		return err
	}
	rejected := strictSharingSchedulingRejected(t, label+" PUT", response)
	strictSharingSchedulingExpectAbsent(ctx, t, t.Client2, wrongPath, label+" sharee object absence")
	strictSharingSchedulingExpectAbsent(ctx, t, t.Client, strings.TrimSuffix(mount.ownerPath, "/")+"/wrong.ics", label+" owner object absence")
	strictSharingSchedulingExpectObject(ctx, t, t.Client2, controlPath, label+" control preserved", controlBody)
	after, err := strictSharingSchedulingCaptureState(ctx, env, strictSharingSchedulingCollections(t, env, mount))
	if err != nil {
		t.Errorf("%s state read-back: %v", label, err)
	} else {
		strictSharingSchedulingExpectState(t, label, before, after)
	}
	if !rejected {
		return fmt.Errorf("wrong organizer was not rejected")
	}
	return nil
}

func strictSharingSchedulingMoveProfile(ctx context.Context, t *harness.T, env *strictSharingSchedulingEnvironment, cleanup *strictSharingSchedulingCleanup, mount *strictSharingSchedulingMount) error {
	label := "19h.9a sharee-move"
	ownerObject := strings.TrimSuffix(mount.ownerPath, "/") + "/shared.ics"
	mountObject := strings.TrimSuffix(mount.mountPath, "/") + "/shared.ics"
	body := strictSharingSchedulingBody(cleanup.flow.token+"-shared", "", "Shared MOVE source")
	if err := strictAvailabilityPut(ctx, t, strings.TrimPrefix(ownerObject, "/"), body, label+" owner source"); err != nil {
		return err
	}
	strictSharingSchedulingExpectObject(ctx, t, t.Client, ownerObject, label+" owner initial", body)
	strictSharingSchedulingExpectObject(ctx, t, t.Client2, mountObject, label+" sharee initial", body)
	ownedSource, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, env, cleanup, "move-control-source")
	if err != nil {
		return err
	}
	ownedDestination, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, env, cleanup, "move-destination")
	if err != nil {
		return err
	}
	controlSource := strings.TrimSuffix(ownedSource, "/") + "/control.ics"
	controlDestination := strings.TrimSuffix(ownedDestination, "/") + "/control.ics"
	controlBody := strictSharingSchedulingBody(cleanup.flow.token+"-move-control", "", "Owned MOVE control")
	if err := strictSharingSchedulingControlPut(ctx, t, cleanup, controlSource, controlBody, label+" owned control PUT"); err != nil {
		return err
	}
	controlResponse, err := strictSharingSchedulingMove(ctx, t, cleanup, controlSource, controlDestination, label+" owned control MOVE")
	if err != nil {
		return err
	}
	controlAccepted := controlResponse.Status == http.StatusCreated || controlResponse.Status == http.StatusNoContent
	controlRejected := controlResponse.Status >= 400 && controlResponse.Status < 500
	if controlAccepted {
		sourceAbsent := strictSharingSchedulingExpectAbsent(ctx, t, t.Client2, controlSource, label+" control source absence")
		destinationPreserved := strictSharingSchedulingExpectObject(ctx, t, t.Client2, controlDestination, label+" control destination", controlBody)
		if !sourceAbsent || !destinationPreserved {
			return fmt.Errorf("owned MOVE control did not complete atomically")
		}
	} else {
		sourcePreserved := strictSharingSchedulingExpectObject(ctx, t, t.Client2, controlSource, label+" refused control source", controlBody)
		destinationAbsent := strictSharingSchedulingExpectAbsent(ctx, t, t.Client2, controlDestination, label+" refused control destination absence")
		if !sourcePreserved || !destinationAbsent {
			return fmt.Errorf("refused owned MOVE control changed state")
		}
		if controlRejected {
			return sharingUnsupported(label + " owned MOVE control was refused")
		}
		t.Errorf("%s owned control MOVE returned HTTP %d, want 201/204", label, controlResponse.Status)
		return fmt.Errorf("owned MOVE control returned HTTP %d", controlResponse.Status)
	}
	actualDestination := strings.TrimSuffix(ownedDestination, "/") + "/shared.ics"
	collections := strictSharingSchedulingCollections(t, env, mount,
		strictSharingSchedulingCollection{label: "MOVE control source", cl: t.Client2, path: ownedSource},
		strictSharingSchedulingCollection{label: "MOVE destination", cl: t.Client2, path: ownedDestination},
	)
	before, err := strictSharingSchedulingCaptureState(ctx, env, collections)
	if err != nil {
		return err
	}
	response, err := strictSharingSchedulingMove(ctx, t, cleanup, mountObject, actualDestination, label+" MOVE")
	if err != nil {
		return err
	}
	rejected := strictSharingSchedulingRejected(t, label+" MOVE", response)
	strictSharingSchedulingExpectObject(ctx, t, t.Client, ownerObject, label+" owner source preserved", body)
	strictSharingSchedulingExpectObject(ctx, t, t.Client2, mountObject, label+" sharee source preserved", body)
	strictSharingSchedulingExpectAbsent(ctx, t, t.Client2, actualDestination, label+" destination absence")
	strictSharingSchedulingExpectObject(ctx, t, t.Client2, controlDestination, label+" unrelated control preserved", controlBody)
	after, err := strictSharingSchedulingCaptureState(ctx, env, collections)
	if err != nil {
		t.Errorf("%s state read-back: %v", label, err)
	} else {
		strictSharingSchedulingExpectState(t, label, before, after)
	}
	if !rejected {
		return fmt.Errorf("sharee MOVE was not rejected")
	}
	return nil
}

func strictSharingSchedulingDefaultProfile(ctx context.Context, t *harness.T, env *strictSharingSchedulingEnvironment, cleanup *strictSharingSchedulingCleanup, mount *strictSharingSchedulingMount) error {
	label := "19h.9a shared-default"
	if _, ok := strictSharingSchedulingDefaultExpect(ctx, t, t.Client2, env.inbox, label+" original", env.originalDefault); !ok {
		return fmt.Errorf("original default calendar changed before the probe")
	}
	owned, err := strictSharingSchedulingCreateOwnedCalendar(ctx, t, env, cleanup, "default-control")
	if err != nil {
		return err
	}
	ownedState := strictDefaultCalendarState{Present: true, Href: owned}
	cleanup.defaultDirty = true
	response, err := strictSharingSchedulingDefaultWrite(ctx, t.Client2, env.inbox, ownedState)
	if err != nil {
		return err
	}
	controlOutcome := strictSharingSchedulingDefaultOutcome(t, label+" owned control PROPPATCH", env.inbox, response)
	current, supported, readErr := strictSharingSchedulingDefaultRead(ctx, t.Client2, env.inbox)
	if readErr != nil || !supported {
		t.Errorf("%s owned control read-back: supported=%v err=%v", label, supported, readErr)
		return fmt.Errorf("owned default control read-back failed")
	}
	if controlOutcome.success {
		if !strictDefaultCalendarSameState(current, ownedState) {
			t.Errorf("%s owned control state = %+v, want %+v", label, current, ownedState)
			return fmt.Errorf("owned default control did not preserve its value")
		}
	} else {
		unchanged := strictDefaultCalendarSameState(current, env.originalDefault)
		if !unchanged {
			t.Errorf("%s owned control changed the default calendar to %+v despite HTTP %d", label, current, response.Status)
			return fmt.Errorf("owned default control mutated state")
		}
		if controlOutcome.rejected {
			cleanup.defaultDirty = false
			return sharingUnsupported(label + " owned-calendar control was refused")
		}
		return fmt.Errorf("owned default control returned HTTP %d", response.Status)
	}
	response, err = strictSharingSchedulingDefaultWrite(ctx, t.Client2, env.inbox, env.originalDefault)
	if err != nil {
		return err
	}
	restoreOutcome := strictSharingSchedulingDefaultOutcome(t, label+" control restoration", env.inbox, response)
	_, restored := strictSharingSchedulingDefaultExpect(ctx, t, t.Client2, env.inbox, label+" control restoration read-back", env.originalDefault)
	if !restoreOutcome.success || !restored {
		return fmt.Errorf("default-calendar control restoration failed")
	}
	cleanup.defaultDirty = false
	before, err := strictSharingSchedulingCaptureState(ctx, env, strictSharingSchedulingCollections(t, env, mount))
	if err != nil {
		return err
	}
	sharedState := strictDefaultCalendarState{Present: true, Href: mount.properties.href}
	cleanup.defaultDirty = true
	response, err = strictSharingSchedulingDefaultWrite(ctx, t.Client2, env.inbox, sharedState)
	if err != nil {
		return err
	}
	outcome := strictSharingSchedulingDefaultOutcome(t, label+" PROPPATCH", env.inbox, response)
	_, preserved := strictSharingSchedulingDefaultExpect(ctx, t, t.Client2, env.inbox, label+" read-back", env.originalDefault)
	if outcome.rejected && preserved {
		cleanup.defaultDirty = false
	}
	after, err := strictSharingSchedulingCaptureState(ctx, env, strictSharingSchedulingCollections(t, env, mount))
	if err != nil {
		t.Errorf("%s state read-back: %v", label, err)
	} else {
		strictSharingSchedulingExpectState(t, label, before, after)
	}
	if !outcome.rejected {
		return fmt.Errorf("shared default calendar was not rejected")
	}
	if !preserved {
		return fmt.Errorf("shared default calendar changed the original value")
	}
	return nil
}

func strictSharingSchedulingProfileRun(ctx context.Context, t *harness.T, env *strictSharingSchedulingEnvironment, profile string) error {
	cleanup := &strictSharingSchedulingCleanup{inbox: env.inbox, originalDefault: env.originalDefault}
	defer func() {
		if cleanup.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictSharingSchedulingCleanupRun(cleanupCtx, t, cleanup); err != nil {
			t.Errorf("19h.9a %s deferred cleanup: %v", profile, err)
		}
	}()
	mount, err := strictSharingSchedulingSetup(ctx, t, env, cleanup, profile)
	if err != nil {
		return err
	}
	switch profile {
	case "wrong-organizer":
		err = strictSharingSchedulingWrongOrganizer(ctx, t, env, cleanup, mount)
	case "sharee-move":
		err = strictSharingSchedulingMoveProfile(ctx, t, env, cleanup, mount)
	case "shared-default":
		err = strictSharingSchedulingDefaultProfile(ctx, t, env, cleanup, mount)
	default:
		err = fmt.Errorf("unknown scheduling profile %q", profile)
	}
	if err != nil {
		return err
	}
	if err := strictSharingSchedulingCleanupRun(ctx, t, cleanup); err != nil {
		t.Errorf("19h.9a %s cleanup: %v", profile, err)
		return err
	}
	return nil
}

func strictSharingSchedulingRun(ctx context.Context, t *harness.T) error {
	sharing, err := strictSharingNotificationEnvironmentDiscover(ctx, t)
	if err != nil {
		return err
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	if inbox == "" {
		return sharingUnsupported("second-user scheduling inbox is unavailable")
	}
	inbox, err = strictSharingResolvePath(t.Client2, "/", inbox)
	if err != nil {
		return err
	}
	original, supported, err := strictSharingSchedulingDefaultRead(ctx, t.Client2, inbox)
	if err != nil {
		return err
	}
	if !supported {
		return sharingUnsupported("second-user schedule-default-calendar-URL property is unavailable")
	}
	env := &strictSharingSchedulingEnvironment{sharing: sharing, ownerClient: t.Client, shareeClient: t.Client2, inbox: inbox, originalDefault: original}
	for _, profile := range []string{"wrong-organizer", "sharee-move", "shared-default"} {
		if err := strictSharingSchedulingProfileRun(ctx, t, env, profile); err != nil {
			return err
		}
	}
	return nil
}
