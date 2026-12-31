package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictResourceSharingAccessPropertyNamespace = "urn:caldavtest:resource-sharing-access"

var strictResourceSharingAccessProfiles = []strictResourceSharingAccessProfile{
	{name: "read-write", access: "read-write"},
	{name: "read-only", access: "read"},
}

type strictResourceSharingAccessProfile struct {
	name   string
	access string
}

type strictResourceSharingAccessFixture struct {
	base              *strictResourceSharingEnforcementFixture
	invite            *strictResourceSharingInviteFixture
	profile           strictResourceSharingAccessProfile
	baselineBody      []byte
	writeBody         []byte
	mount             string
	replyTarget       string
	initialInviteHref string
	generated         map[string]bool
	transfer          *strictResourceSharingTransferState
	cleaned           bool
}

type strictResourceSharingAccessObservation struct {
	homes         map[string]map[string]strictResourceSharingEnforcementHomeValue
	notifications map[string]map[string]strictSharingSchedulingNotificationValue
}

func strictResourceSharingAccessRequired(f *discovery.Features) bool {
	return strictResourceSharingInviteRequired(f)
}

func strictResourceSharingAccessSetupError(t *harness.T, err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return err
	}
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return sharingUnsupported(err.Error())
	}
	var resourceUnavailable *strictResourceSharingUnavailable
	if errors.As(err, &resourceUnavailable) {
		return sharingUnsupported(err.Error())
	}
	t.Errorf("19l.8 access setup: %v", err)
	return err
}

func strictResourceSharingAccessNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	collection, err := strictSharingNotificationURL(ctx, principal.cl, principal.principal)
	if err != nil {
		return err
	}
	if collection == "" {
		t.Notef("19l.8 %s notification collection is not advertised; invitation reply discovery will be required only for invite-noresponse sharing", principal.name)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, collection)
	if err != nil {
		return err
	}
	principal.notifications = resolved
	t.Notef("19l.8 %s notification collection was discovered through the non-normative CS:notification-URL hint only", principal.name)
	return nil
}

func strictResourceSharingAccessValidateOwner(t *harness.T, fixture *strictResourceSharingAccessFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.8 " + fixture.profile.name + " owner collection"
	if _, err := strictResourceSharingRequireSupportedShare(t, label, state.supported); err != nil {
		return err
	}
	current, err := strictResourceSharingCurrentPrivileges(t, label, state.current)
	if err != nil {
		return err
	}
	share := strictResourceSharingPrivilegeName{space: davNamespace, local: "share"}
	if current[share] == 0 {
		return sharingUnsupported("owner does not have DAV:share on the fresh fixture")
	}
	if err := strictResourceSharingEnforcementOwnerHref(t, label, state, fixture.base.principals[0].principal); err != nil {
		return err
	}
	if err := strictResourceSharingInitialAccess(t, label, state.shareAccess, state.accessFound); err != nil {
		return err
	}
	return strictResourceSharingEnforcementEmptyInvite(t, label, state.invite, state.inviteFound)
}

func strictResourceSharingAccessOwner(fixture *strictResourceSharingAccessFixture, path string) *strictResourceSharingEnforcementPrincipal {
	second := fixture.base.principals[1]
	if second.home != "" && (path == second.home || strings.HasPrefix(path, strings.TrimSuffix(second.home, "/")+"/")) {
		return second
	}
	return fixture.base.principals[0]
}

func strictResourceSharingAccessCleanup(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, label string) error {
	var first error
	record := func(err error) {
		if err != nil && first == nil {
			first = err
		}
	}
	paths := []string{}
	for path := range fixture.generated {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		principal := strictResourceSharingAccessOwner(fixture, path)
		if err := strictSharingDeleteVerified(ctx, principal.cl, path, label+" generated object "+path); err != nil {
			record(err)
			continue
		}
		delete(fixture.generated, path)
	}
	if fixture.mount != "" {
		principal := fixture.base.principals[1]
		if err := strictSharingDeleteVerified(ctx, principal.cl, fixture.mount, label+" mount "+fixture.mount); err != nil {
			record(err)
		} else {
			fixture.mount = ""
		}
	}
	if err := strictResourceSharingInviteCleanup(ctx, t, fixture.invite, label); err != nil {
		record(err)
	}
	return first
}

func strictResourceSharingAccessAcceptBody(fixture *strictResourceSharingAccessFixture) []byte {
	second := fixture.base.principals[1]
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:invite-reply xmlns:D="DAV:"><D:invite-accepted/><D:create-in><D:href>` + xmlEsc(second.home) + `</D:href></D:create-in></D:invite-reply>`)
}

func strictResourceSharingAccessPropertyXML(name strictSharingPropertyName, value string) string {
	if name.space == davNamespace {
		return `<D:` + name.local + ` xmlns:D="DAV:">` + xmlEsc(value) + `</D:` + name.local + `>`
	}
	return `<X:` + name.local + ` xmlns:X="` + name.space + `">` + xmlEsc(value) + `</X:` + name.local + `>`
}

func strictResourceSharingAccessReadProperty(ctx context.Context, cl *client.Client, path string, name strictSharingPropertyName) (string, bool, error) {
	property, err := strictSharingReadPropertyNode(ctx, cl, path, name, true)
	if err != nil {
		return "", false, err
	}
	if property == nil {
		return "", false, nil
	}
	if len(property.Children) != 0 {
		return "", false, fmt.Errorf("PROPFIND %s returned child elements in {%s}%s", path, name.space, name.local)
	}
	return strings.TrimSpace(strictXMLText(property)), true, nil
}

func strictResourceSharingAccessWriteProperty(ctx context.Context, t *harness.T, cl *client.Client, path, label string, name strictSharingPropertyName, value string) (bool, bool, error) {
	response, err := strictSharingRequest(ctx, cl, "PROPPATCH", path, dav.PropPatchSetBody(strictResourceSharingAccessPropertyXML(name, value)), "")
	if err != nil {
		return false, false, err
	}
	strictNoteStatus(t, label+" PROPPATCH", response)
	accepted, refused := strictSharingPerUserWriteResponse(t, response, path, name, label)
	if accepted || refused {
		return accepted, refused, nil
	}
	t.Errorf("%s returned HTTP %d without one successful or 4xx property result", label, response.Status)
	return false, false, fmt.Errorf("%s property response differs", label)
}

func strictResourceSharingAccessObjectPath(collection, name string) string {
	return strings.TrimSuffix(collection, "/") + "/" + name
}

func strictResourceSharingAccessAbsent(ctx context.Context, t *harness.T, cl *client.Client, path, label string) error {
	response, err := strictSharingRequest(ctx, cl, "GET", path, nil, "")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" GET", response)
	if response.Status == http.StatusOK {
		t.Errorf("%s GET returned HTTP 200 for an object that must be absent", label)
		return fmt.Errorf("%s object is visible", label)
	}
	if response.Status != http.StatusNotFound && response.Status != http.StatusForbidden && response.Status != http.StatusMethodNotAllowed {
		t.Errorf("%s GET returned HTTP %d, want absence or existence-hiding 403/404/405", label, response.Status)
		return fmt.Errorf("%s GET status differs", label)
	}
	probe, err := strictSharingRequest(ctx, cl, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), "0")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PROPFIND", probe)
	if probe.Status == http.StatusMultiStatus {
		t.Errorf("%s PROPFIND returned HTTP 207 for an object that must be absent despite GET HTTP %d", label, response.Status)
		return fmt.Errorf("%s hidden object remains", label)
	}
	if probe.Status != http.StatusNotFound && probe.Status != http.StatusForbidden && probe.Status != http.StatusMethodNotAllowed {
		t.Errorf("%s PROPFIND returned HTTP %d, want absence or existence-hiding 403/404/405", label, probe.Status)
		return fmt.Errorf("%s PROPFIND status differs", label)
	}
	t.Notef("%s remained absent with GET HTTP %d and PROPFIND HTTP %d", label, response.Status, probe.Status)
	return nil
}

func strictResourceSharingAccessObserve(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) (strictResourceSharingAccessObservation, error) {
	observation := strictResourceSharingAccessObservation{
		homes:         map[string]map[string]strictResourceSharingEnforcementHomeValue{},
		notifications: map[string]map[string]strictSharingSchedulingNotificationValue{},
	}
	for _, principal := range fixture.base.principals {
		home, err := strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return observation, err
		}
		observation.homes[principal.name] = home
		if principal.notifications == "" {
			continue
		}
		notifications, err := strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return observation, err
		}
		observation.notifications[principal.name] = notifications
	}
	return observation, nil
}

func strictResourceSharingAccessCompareObservation(t *harness.T, fixture *strictResourceSharingAccessFixture, before, after strictResourceSharingAccessObservation, label string) error {
	for _, principal := range fixture.base.principals {
		if !strictResourceSharingEnforcementHomesEqual(before.homes[principal.name], after.homes[principal.name]) {
			t.Errorf("%s changed %s calendar-home membership or sharing properties", label, principal.name)
			return fmt.Errorf("%s %s home changed", label, principal.name)
		}
		if principal.notifications != "" && !strictSharingSchedulingNotificationsEqual(before.notifications[principal.name], after.notifications[principal.name]) {
			t.Errorf("%s changed %s notifications", label, principal.name)
			return fmt.Errorf("%s %s notifications changed", label, principal.name)
		}
	}
	return nil
}

func strictResourceSharingAccessReadWrite(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	label := "19l.8 read-write child PUT"
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	mountObject := strictResourceSharingAccessObjectPath(fixture.mount, "readwrite-write.ics")
	ownerObject := strictResourceSharingAccessObjectPath(fixture.base.calendar, "readwrite-write.ics")
	fixture.generated[mountObject] = true
	fixture.generated[ownerObject] = true
	if err := strictResourceSharingAccessAbsent(ctx, t, second.cl, mountObject, label+" mount precondition"); err != nil {
		return err
	}
	if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, ownerObject, label+" owner precondition"); err != nil {
		return err
	}
	before, err := strictResourceSharingAccessObserve(ctx, t, fixture)
	if err != nil {
		return err
	}
	response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPut, Path: mountObject, Body: fixture.writeBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d, want successful read-write creation", label, response.Status)
		return fmt.Errorf("read-write child write was refused")
	}
	if response.Status != http.StatusCreated {
		t.Notef("%s returned HTTP %d; the access requirement is successful creation rather than a universal status", label, response.Status)
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, mountObject, label+" mount read-back", fixture.writeBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, ownerObject, label+" owner reflection", fixture.writeBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, fixture.base.object, label+" owner baseline preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics"), label+" mount baseline preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	after, err := strictResourceSharingAccessObserve(ctx, t, fixture)
	if err != nil {
		return err
	}
	if err := strictResourceSharingAccessCompareObservation(t, fixture, before, after, label); err != nil {
		return err
	}
	t.Notef("%s created semantically identical child data in the mount and owner instances with HTTP %d", label, response.Status)
	return nil
}

func strictResourceSharingAccessReadOnly(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	label := "19l.8 read-only child PUT"
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	mountObject := strictResourceSharingAccessObjectPath(fixture.mount, "readonly-write.ics")
	ownerObject := strictResourceSharingAccessObjectPath(fixture.base.calendar, "readonly-write.ics")
	fixture.generated[mountObject] = true
	fixture.generated[ownerObject] = true
	if err := strictResourceSharingAccessAbsent(ctx, t, second.cl, mountObject, label+" mount precondition"); err != nil {
		return err
	}
	if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, ownerObject, label+" owner precondition"); err != nil {
		return err
	}
	before, err := strictResourceSharingAccessObserve(ctx, t, fixture)
	if err != nil {
		return err
	}
	response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPut, Path: mountObject, Body: fixture.writeBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status < 400 || response.Status >= 500 {
		t.Errorf("%s returned HTTP %d, want a recorded 4xx refusal without a universal status or XML error", label, response.Status)
		return fmt.Errorf("read-only child write was not refused")
	}
	t.Notef("%s refused the ordinary content write with HTTP %d; no universal denial status or XML error is assigned", label, response.Status)
	if err := strictResourceSharingAccessAbsent(ctx, t, second.cl, mountObject, label+" mount postcondition"); err != nil {
		return err
	}
	if err := strictResourceSharingAccessAbsent(ctx, t, owner.cl, ownerObject, label+" owner postcondition"); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, fixture.base.object, label+" owner baseline preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics"), label+" mount baseline preservation", fixture.baselineBody, false); err != nil {
		return err
	}
	after, err := strictResourceSharingAccessObserve(ctx, t, fixture)
	if err != nil {
		return err
	}
	if err := strictResourceSharingAccessCompareObservation(t, fixture, before, after, label); err != nil {
		return err
	}
	return nil
}

func strictResourceSharingAccessLiveProperty(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) error {
	label := "19l.8 read-write live-property profile"
	name := strictSharingPropertyName{space: davNamespace, local: "displayname"}
	value := fixture.base.token + "-live-propagated"
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	ownerBefore, ownerBeforePresent, err := strictResourceSharingAccessReadProperty(ctx, owner.cl, fixture.base.calendar, name)
	if err != nil {
		return err
	}
	mountBefore, mountBeforePresent, err := strictResourceSharingAccessReadProperty(ctx, second.cl, fixture.mount, name)
	if err != nil {
		return err
	}
	accepted, refused, err := strictResourceSharingAccessWriteProperty(ctx, t, second.cl, fixture.mount, label, name, value)
	if err != nil {
		return err
	}
	ownerAfter, ownerAfterPresent, err := strictResourceSharingAccessReadProperty(ctx, owner.cl, fixture.base.calendar, name)
	if err != nil {
		return err
	}
	mountAfter, mountAfterPresent, err := strictResourceSharingAccessReadProperty(ctx, second.cl, fixture.mount, name)
	if err != nil {
		return err
	}
	if accepted {
		if !mountAfterPresent || mountAfter != value {
			t.Errorf("%s accepted DAV:displayname but mount read-back = %q present=%t, want %q", label, mountAfter, mountAfterPresent, value)
			return fmt.Errorf("accepted live-property read-back differs")
		}
		if !ownerAfterPresent || ownerAfter != value {
			t.Errorf("%s accepted DAV:displayname with mount value %q but owner value %q present=%t; live properties MUST NOT be per-instance", label, mountAfter, ownerAfter, ownerAfterPresent)
			return fmt.Errorf("live property became per-instance or was not propagated")
		}
		t.Notef("%s accepted DAV:displayname and propagated %q to both instances; no per-instance live-property divergence is allowed", label, value)
		return nil
	}
	if refused {
		if ownerAfter != ownerBefore || ownerAfterPresent != ownerBeforePresent || mountAfter != mountBefore || mountAfterPresent != mountBeforePresent {
			t.Errorf("%s refused DAV:displayname but changed owner from %q present=%t to %q present=%t or mount from %q present=%t to %q present=%t", label, ownerBefore, ownerBeforePresent, ownerAfter, ownerAfterPresent, mountBefore, mountBeforePresent, mountAfter, mountAfterPresent)
			return fmt.Errorf("refused live-property write mutated state")
		}
		t.Notef("%s refused the DAV:displayname probe without mutation; displayname writing is not required despite the draft's conflicting personal-property example", label)
		return nil
	}
	return fmt.Errorf("live-property response was neither accepted nor refused")
}

func strictResourceSharingAccessDeadProperty(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture) (bool, error) {
	label := "19l.8 read-only dead-property profile"
	name := strictSharingPropertyName{space: strictResourceSharingAccessPropertyNamespace, local: "per-instance"}
	value := fixture.base.token + "-designated-dead"
	owner := fixture.base.principals[0]
	second := fixture.base.principals[1]
	ownerBefore, ownerBeforePresent, err := strictResourceSharingAccessReadProperty(ctx, owner.cl, fixture.base.calendar, name)
	if err != nil {
		return false, err
	}
	mountBefore, mountBeforePresent, err := strictResourceSharingAccessReadProperty(ctx, second.cl, fixture.mount, name)
	if err != nil {
		return false, err
	}
	if ownerBeforePresent || mountBeforePresent {
		t.Errorf("%s fresh fixture already contains the candidate property owner=%q present=%t mount=%q present=%t", label, ownerBefore, ownerBeforePresent, mountBefore, mountBeforePresent)
		return false, fmt.Errorf("dead-property fixture is not fresh")
	}
	accepted, refused, err := strictResourceSharingAccessWriteProperty(ctx, t, second.cl, fixture.mount, label, name, value)
	if err != nil {
		return false, err
	}
	ownerAfter, ownerAfterPresent, err := strictResourceSharingAccessReadProperty(ctx, owner.cl, fixture.base.calendar, name)
	if err != nil {
		return false, err
	}
	mountAfter, mountAfterPresent, err := strictResourceSharingAccessReadProperty(ctx, second.cl, fixture.mount, name)
	if err != nil {
		return false, err
	}
	if accepted {
		if !mountAfterPresent || mountAfter != value {
			t.Errorf("%s accepted the candidate dead property but mount read-back = %q present=%t, want %q", label, mountAfter, mountAfterPresent, value)
			return false, fmt.Errorf("accepted dead-property read-back differs")
		}
		if !ownerAfterPresent && ownerAfter == ownerBefore {
			t.Notef("%s confirmed a designated per-instance dead property: read-only mount write stored %q while the owner instance remained unchanged; this exception is separate from ordinary read-only content denial", label, value)
			return true, nil
		}
		if ownerAfterPresent && ownerAfter == value {
			t.Notef("%s candidate dead property propagated to the owner; arbitrary dead properties are only MAY per-instance, so this propagated profile does not confirm the mandatory designated-property profile", label)
			return false, nil
		}
		t.Errorf("%s changed the owner candidate from %q present=%t to %q present=%t after mount write %q", label, ownerBefore, ownerBeforePresent, ownerAfter, ownerAfterPresent, mountAfter)
		return false, fmt.Errorf("dead-property owner state changed unexpectedly")
	}
	if refused {
		if ownerAfter != ownerBefore || ownerAfterPresent != ownerBeforePresent || mountAfter != mountBefore || mountAfterPresent != mountBeforePresent {
			t.Errorf("%s refused the candidate dead property but changed owner from %q present=%t to %q present=%t or mount from %q present=%t to %q present=%t", label, ownerBefore, ownerBeforePresent, ownerAfter, ownerAfterPresent, mountBefore, mountBeforePresent, mountAfter, mountAfterPresent)
			return false, fmt.Errorf("refused dead-property write mutated state")
		}
		t.Notef("%s refused the arbitrary candidate dead property without mutation; this is allowed by the MAY rule and leaves the mandatory designated per-instance profile unconfirmed", label)
		return false, nil
	}
	return false, fmt.Errorf("dead-property response was neither accepted nor refused")
}

func strictResourceSharingAccessDiscoverMount(ctx context.Context, t *harness.T, fixture *strictResourceSharingAccessFixture, before map[string]strictResourceSharingEnforcementHomeValue, label string) error {
	second := fixture.base.principals[1]
	current, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	added := []string{}
	for path := range current {
		if _, exists := before[path]; !exists {
			added = append(added, path)
		}
	}
	if len(added) != 1 {
		t.Errorf("%s %s mount discovery found %d new home members, want exactly one", label, fixture.profile.name, len(added))
		return fmt.Errorf("mount discovery found %d candidates", len(added))
	}
	fixture.mount = added[0]
	response, err := strictResourceSharingPropfind(ctx, t, second.cl, fixture.mount, label+" "+fixture.profile.name+" mount", "<D:resourcetype/>", "<D:share-access/>", "<D:share-resource-uri/>")
	if err != nil {
		return err
	}
	resourcetype, _, err := strictResourceSharingProperty(t, response, davNamespace, "resourcetype", label+" mount resourcetype", true)
	if err != nil {
		return err
	}
	if strictXMLFirst(resourcetype, davNamespace, "collection") == nil || strictXMLFirst(resourcetype, caldavNamespace, "calendar") == nil {
		t.Errorf("%s %s mount %s is not a CALDAV calendar collection", label, fixture.profile.name, fixture.mount)
		return fmt.Errorf("mount resourcetype differs")
	}
	access, found, err := strictResourceSharingProperty(t, response, davNamespace, "share-access", label+" mount share-access", true)
	if err != nil {
		return err
	}
	if !found || len(access.Children) != 1 || access.Children[0].Name.Space != davNamespace || access.Children[0].Name.Local != fixture.profile.access {
		t.Errorf("%s %s mount share-access does not contain exactly DAV:%s", label, fixture.profile.name, fixture.profile.access)
		return fmt.Errorf("mount access differs")
	}
	t.Notef("%s %s discovered mount %s with DAV:%s access", label, fixture.profile.name, fixture.mount, fixture.profile.access)
	return nil
}

func strictResourceSharingAccessRunProfile(ctx context.Context, t *harness.T, profile strictResourceSharingAccessProfile) (returnErr error) {
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{{name: "owner", cl: t.Client}, {name: "second", cl: t.Client2}}
	invite := &strictResourceSharingInviteFixture{base: base, owned: map[string]bool{}, resourceElements: map[string]bool{}}
	fixture := &strictResourceSharingAccessFixture{base: base, invite: invite, profile: profile, generated: map[string]bool{}}
	defer func() {
		if fixture.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingAccessCleanup(cleanupCtx, t, fixture, "19l.8 "+profile.name+" deferred cleanup"); err != nil {
			if returnErr == nil || errors.Is(returnErr, fixtures.ErrUnsupported) {
				returnErr = err
			} else {
				t.Notef("19l.8 %s deferred cleanup: %v", profile.name, err)
			}
		}
	}()
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingAccessSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingAccessSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingAccessNotificationPath(ctx, t, principal); err != nil {
			return strictResourceSharingAccessSetupError(t, err)
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingAccessSetupError(t, err)
		}
	}
	owner := base.principals[0]
	second := base.principals[1]
	if strictHrefPath(owner.principal) == strictHrefPath(second.principal) || strictHrefPath(owner.home) == strictHrefPath(second.home) {
		return sharingUnsupported("owner and second principals and homes must be distinct")
	}
	if strictHrefPath(owner.principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(owner.home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.8 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-access-"+profile.name)
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-access-"+profile.name, "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.8 "+profile.name+" collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.8 "+profile.name+" initial owner collection", true)
	if err != nil {
		return strictResourceSharingAccessSetupError(t, err)
	}
	if err := strictResourceSharingAccessValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = strictResourceSharingAccessObjectPath(base.calendar, "baseline.ics")
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	fixture.baselineBody = icalEvent(t.Fixtures.Path("resource-sharing-access-"+profile.name)+"@caldavtest.local", "20260909T090000Z", "20260909T100000Z", "Resource sharing access "+profile.name)
	fixture.writeBody = icalEvent(t.Fixtures.Path("resource-sharing-access-"+profile.name+"-write")+"@caldavtest.local", "20260909T110000Z", "20260909T120000Z", "Resource sharing access write "+profile.name)
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), fixture.baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.8 "+profile.name+" baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.8 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.8 %s baseline PUT returned HTTP %d, want 201", profile.name, created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.8 "+profile.name+" baseline read-back", fixture.baselineBody, false); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.8 %s %s notification baseline: %w", profile.name, principal.name, err)
		}
	}
	beforeNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		beforeNotifications, err = strictResourceSharingInviteCapture(ctx, second.cl, second.notifications)
		if err != nil {
			return fmt.Errorf("19l.8 %s invitation before capture: %w", profile.name, err)
		}
	}
	shareResponse, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(base.calendar, "/"), strictResourceSharingInviteBody(invite, "addition", profile.access), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if err := strictResourceSharingMutationResponse(t, "19l.8 "+profile.name+" invitation POST", shareResponse); err != nil {
		return err
	}
	addition, err := strictResourceSharingInviteReadSharee(ctx, t, invite, "19l.8 "+profile.name+" invitation invite read-back")
	if err != nil {
		return err
	}
	if addition.status != "invite-noresponse" && addition.status != "invite-accepted" || addition.access != profile.access {
		t.Errorf("19l.8 %s initial invite status/access = %s/%s, want invite-noresponse or invite-accepted with %s", profile.name, addition.status, addition.access, profile.access)
		return fmt.Errorf("initial invitation state differs")
	}
	afterNotifications := map[string]strictResourceSharingInviteValue{}
	if second.notifications != "" {
		afterNotifications, err = strictResourceSharingInviteCaptureChange(ctx, second.cl, second.notifications, beforeNotifications)
		if err != nil {
			return fmt.Errorf("19l.8 %s invitation capture: %w", profile.name, err)
		}
	}
	homeBefore, err := strictResourceSharingEnforcementHomeSnapshot(ctx, second.cl, second.home)
	if err != nil {
		return err
	}
	if addition.status == "invite-accepted" {
		strictResourceSharingInviteTrackNew(invite, beforeNotifications, afterNotifications)
		if !strictResourceSharingInviteStatesEqual(beforeNotifications, afterNotifications) {
			href, value, deltaErr := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.8 "+profile.name+" instant invitation")
			if deltaErr != nil {
				t.Errorf("%v", deltaErr)
				return deltaErr
			}
			fixture.initialInviteHref = href
			if _, parseErr := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-accepted", profile.access, false); parseErr != nil {
				t.Errorf("19l.8 %s instant invitation %s: %v", profile.name, href, parseErr)
				return parseErr
			}
		} else {
			t.Notef("19l.8 %s instant sharing emitted no observable invitation notification; mount and owner reflection remain mandatory", profile.name)
		}
		t.Notef("19l.8 %s server uses instant-accepted sharing", profile.name)
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, second.originalHome, "19l.8"); err != nil {
			return err
		}
	} else {
		if second.notifications == "" {
			return sharingUnsupported("invite-noresponse sharing has no discoverable notification collection or reply-url")
		}
		if !strictResourceSharingEnforcementHomesEqual(homeBefore, second.originalHome) {
			t.Notef("19l.8 %s sharee home changed before accept; new mount creation is unconfirmable", profile.name)
			return sharingUnsupported("a sharee home member already exists before accept")
		}
		href, value, err := strictResourceSharingInviteDelta(invite, beforeNotifications, afterNotifications, "19l.8 "+profile.name+" invitation")
		if err != nil {
			t.Errorf("%v", err)
			return err
		}
		document, err := strictResourceSharingInviteParseDocument(second.cl, base.calendar, owner.principal, value, "invite-noresponse", profile.access, true)
		if err != nil {
			t.Errorf("19l.8 %s invitation %s: %v", profile.name, href, err)
			return err
		}
		fixture.initialInviteHref = href
		fixture.replyTarget, err = strictResourceSharingAcceptReplyURL(second.cl, href, document.replyURL)
		if err != nil {
			var unsafe *strictResourceSharingAcceptUnsafeURL
			if errors.As(err, &unsafe) {
				t.Notef("19l.8 %s %v; the target is not followed", profile.name, err)
				return sharingUnsupported("reply-url is outside the authenticated origin")
			}
			t.Errorf("19l.8 %s reply-url: %v", profile.name, err)
			return err
		}
		invite.resourceURI = document.resourceURI
		for _, element := range document.elements {
			invite.resourceElements[element] = true
		}
		response, err := second.cl.Do(ctx, client.Request{Method: http.MethodPost, Path: fixture.replyTarget, Body: strictResourceSharingAccessAcceptBody(fixture), Headers: map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, "19l.8 "+profile.name+" accept POST", response)
		if response.Status < 200 || response.Status >= 300 {
			t.Errorf("19l.8 %s accept returned HTTP %d, want success", profile.name, response.Status)
			return fmt.Errorf("accept response status differs")
		}
		t.Notef("19l.8 %s accept returned HTTP %d with %d Location values; mount discovery uses the authenticated home comparison and does not follow Location", profile.name, response.Status, len(response.Headers.Values("Location")))
		if err := strictResourceSharingAccessDiscoverMount(ctx, t, fixture, homeBefore, "19l.8"); err != nil {
			return err
		}
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, owner.cl, base.object, "19l.8 "+profile.name+" owner baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, second.cl, strictResourceSharingAccessObjectPath(fixture.mount, "baseline.ics"), "19l.8 "+profile.name+" mount baseline", fixture.baselineBody, false); err != nil {
		return err
	}
	if profile.access == "read-write" {
		if err := strictResourceSharingAccessReadWrite(ctx, t, fixture); err != nil {
			return err
		}
		if err := strictResourceSharingAccessLiveProperty(ctx, t, fixture); err != nil {
			return err
		}
	} else {
		if err := strictResourceSharingAccessReadOnly(ctx, t, fixture); err != nil {
			return err
		}
		confirmed, err := strictResourceSharingAccessDeadProperty(ctx, t, fixture)
		if err != nil {
			return err
		}
		if !confirmed {
			return sharingUnsupported("no designated per-instance property was confirmed; arbitrary dead-property refusal or propagation is recorded as an implementation profile rather than a failure")
		}
	}
	t.Notef("19l.8 %s completed access enforcement and property-profile checks", profile.name)
	cleanupErr := strictResourceSharingAccessCleanup(ctx, t, fixture, "19l.8 "+profile.name+" explicit cleanup")
	fixture.cleaned = true
	base.cleaned = true
	return cleanupErr
}

func strictResourceSharingAccessRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return sharingUnsupported("second user is unavailable")
	}
	t.Notef("19l.8 arbitrary dead properties are only MAY per-instance; only confirmed nonpropagation is treated as a designated per-instance profile, while refusal or propagation is recorded as unconfirmed")
	t.Notef("19l.8 DAV:displayname is used only as a live-property probe: refusal is recorded, and an accepted read-write write must propagate because live properties MUST NOT be per-instance despite the conflicting example")
	t.Notef("19l.8 per-instance properties on children are only MAY and are not required; instance-dependent sharing roles remain separate in 19l.8a")
	for _, profile := range strictResourceSharingAccessProfiles {
		if err := strictResourceSharingAccessRunProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}
