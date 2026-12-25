package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictResourceSharingMutationFixture struct {
	base               *strictResourceSharingEnforcementFixture
	additionStatuses   map[string]string
	readditionStatuses map[string]string
}

type strictResourceSharingMutationSharee struct {
	href   string
	status string
	access string
}

type strictResourceSharingMutationExpectation struct {
	href    string
	access  string
	status  string
	initial bool
}

type strictResourceSharingMutationInviteValue struct {
	invite  *strictXMLNode
	present bool
}

func strictResourceSharingMutationRequired(f *discovery.Features) bool {
	return twoUsersDAV(f) && f.HasThirdUser && f.HasACL && calRequired(f) && f.CurrentPrincipal != ""
}

func strictResourceSharingMutationSetupError(t *harness.T, err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return sharingUnsupported(err.Error())
	}
	var resourceUnavailable *strictResourceSharingUnavailable
	if errors.As(err, &resourceUnavailable) {
		return sharingUnsupported(err.Error())
	}
	t.Errorf("19l.3 mutation setup: %v", err)
	return err
}

func strictResourceSharingMutationNotificationPath(ctx context.Context, t *harness.T, principal *strictResourceSharingEnforcementPrincipal) error {
	response, err := strictSharingRequest(ctx, principal.cl, "PROPFIND", principal.principal, dav.PropfindBody(false, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`), "0")
	if err != nil {
		return err
	}
	if response.Status != http.StatusMultiStatus {
		t.Notef("19l.3 %s notification collection is not observable: notification-URL PROPFIND returned HTTP %d", principal.name, response.Status)
		return nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Notef("19l.3 %s notification collection is not observable: malformed notification-URL response: %v", principal.name, err)
		return nil
	}
	responseNode := strictXMLResponse(root, principal.principal)
	property := strictXMLProperty(responseNode, calendarserverNS, "notification-URL", 200)
	if property == nil {
		t.Notef("19l.3 %s notification collection is not advertised; notification cleanup observation is reduced", principal.name)
		return nil
	}
	href, err := strictSharingSingleHref(property)
	if err != nil {
		t.Notef("19l.3 %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	resolved, err := strictSharingResolvePath(principal.cl, principal.principal, href)
	if err != nil {
		t.Notef("19l.3 %s notification collection is not observable: %v", principal.name, err)
		return nil
	}
	principal.notifications = resolved
	t.Notef("19l.3 %s notification collection was discovered through the non-normative CS:notification-URL hint for cleanup only", principal.name)
	return nil
}

func strictResourceSharingMutationValidateOwner(t *harness.T, fixture *strictResourceSharingMutationFixture, state strictResourceSharingEnforcementResource) error {
	label := "19l.3 owner collection"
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

func strictResourceSharingMutationResponse(t *harness.T, label string, response *client.Response) error {
	strictNoteStatus(t, label, response)
	valid := true
	if response.Status != http.StatusNoContent {
		t.Errorf("%s returned HTTP %d, want 204 No Content", label, response.Status)
		valid = false
	}
	if len(response.Body) != 0 {
		t.Errorf("%s returned %d body bytes, want an empty 204 response", label, len(response.Body))
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s response differs", label)
	}
	return nil
}

func strictResourceSharingMutationBody(fixture *strictResourceSharingMutationFixture, operation string) ([]byte, error) {
	access := map[string][2]string{
		"addition":     {"read", "read-write"},
		"modification": {"read-write", "read"},
		"removal":      {"no-access", "no-access"},
		"readdition":   {"read", "read-write"},
		"mixed":        {"read-write", "no-access"},
	}[operation]
	if access[0] == "" {
		return nil, fmt.Errorf("unknown mutation operation %q", operation)
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:share-resource xmlns:D="DAV:">`)
	for index, name := range []string{"second", "third"} {
		principal := fixture.base.principals[index+1].principal
		marker := fixture.base.token + "-" + operation + "-" + name
		body.WriteString(`<D:sharee><D:href>` + xmlEsc(principal) + `</D:href>`)
		body.WriteString(`<D:prop><D:displayname>` + xmlEsc(marker) + `</D:displayname></D:prop>`)
		body.WriteString(`<D:comment>` + xmlEsc(marker) + `</D:comment>`)
		body.WriteString(`<D:share-access><D:` + access[index] + `/></D:share-access></D:sharee>`)
	}
	body.WriteString(`</D:share-resource>`)
	return []byte(body.String()), nil
}

func strictResourceSharingMutationInviteState(ctx context.Context, t *harness.T, path, label string) (strictResourceSharingMutationInviteValue, error) {
	state := strictResourceSharingMutationInviteValue{}
	response, err := strictResourceSharingPropfind(ctx, t, t.Client, path, label, "<D:invite/>")
	if err != nil {
		return state, err
	}
	state.invite, state.present, err = strictResourceSharingProperty(t, response, davNamespace, "invite", label+" invite", false)
	return state, err
}

func strictResourceSharingMutationParseInvite(t *harness.T, label string, state strictResourceSharingMutationInviteValue) ([]strictResourceSharingMutationSharee, error) {
	if !state.present {
		return nil, nil
	}
	invite := state.invite
	if invite == nil || invite.Name.Space != davNamespace || invite.Name.Local != "invite" {
		t.Errorf("%s has an invalid DAV:invite root", label)
		return nil, fmt.Errorf("%s invite root differs", label)
	}
	sharees := []strictResourceSharingMutationSharee{}
	for _, candidate := range strictXMLChildren(invite, davNamespace, "sharee") {
		hrefs := strictXMLChildren(candidate, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			t.Errorf("%s sharee has %d hrefs, want one nonempty href", label, len(hrefs))
			return nil, fmt.Errorf("%s sharee href differs", label)
		}
		href := strings.TrimSpace(strictXMLText(hrefs[0]))
		for _, existing := range sharees {
			if strictSameHref(existing.href, href) {
				t.Errorf("%s contains duplicate sharee %s", label, href)
				return nil, fmt.Errorf("%s duplicate sharee", label)
			}
		}
		status := ""
		for _, child := range candidate.Children {
			if child.Name.Space != davNamespace {
				continue
			}
			switch child.Name.Local {
			case "invite-noresponse", "invite-accepted", "invite-declined", "invite-invalid":
				if status != "" {
					t.Errorf("%s sharee %s has multiple invitation statuses", label, href)
					return nil, fmt.Errorf("%s multiple statuses", label)
				}
				status = child.Name.Local
			}
		}
		if status == "" {
			t.Errorf("%s sharee %s has no recognized invitation status", label, href)
			return nil, fmt.Errorf("%s status is missing", label)
		}
		accessNodes := strictXMLChildren(candidate, davNamespace, "share-access")
		if len(accessNodes) != 1 || len(accessNodes[0].Children) != 1 {
			t.Errorf("%s sharee %s has an invalid DAV:share-access shape", label, href)
			return nil, fmt.Errorf("%s share-access shape differs", label)
		}
		access := accessNodes[0].Children[0]
		if access.Name.Space != davNamespace || access.Name.Local != "read" && access.Name.Local != "read-write" {
			t.Errorf("%s sharee %s has access {%s}%s, want DAV:read or DAV:read-write", label, href, access.Name.Space, access.Name.Local)
			return nil, fmt.Errorf("%s share-access differs", label)
		}
		sharees = append(sharees, strictResourceSharingMutationSharee{href: href, status: status, access: access.Name.Local})
	}
	return sharees, nil
}

func strictResourceSharingMutationExpect(t *harness.T, label string, state strictResourceSharingMutationInviteValue, want []strictResourceSharingMutationExpectation) (map[string]string, error) {
	sharees, err := strictResourceSharingMutationParseInvite(t, label, state)
	if err != nil {
		return nil, err
	}
	if len(sharees) != len(want) {
		t.Errorf("%s DAV:invite contains %d sharees, want %d", label, len(sharees), len(want))
		return nil, fmt.Errorf("%s invite cardinality differs", label)
	}
	statuses := map[string]string{}
	for _, expected := range want {
		var matched *strictResourceSharingMutationSharee
		for index := range sharees {
			if strictSameHref(sharees[index].href, expected.href) {
				matched = &sharees[index]
				break
			}
		}
		if matched == nil {
			t.Errorf("%s DAV:invite omits sharee %s", label, expected.href)
			return nil, fmt.Errorf("%s sharee is missing", label)
		}
		if matched.access != expected.access {
			t.Errorf("%s sharee %s access = %q, want %q", label, expected.href, matched.access, expected.access)
			return nil, fmt.Errorf("%s access differs", label)
		}
		if expected.initial && matched.status != "invite-noresponse" && matched.status != "invite-accepted" {
			t.Errorf("%s new sharee %s has status %q, want invite-noresponse or instant invite-accepted", label, expected.href, matched.status)
			return nil, fmt.Errorf("%s initial status differs", label)
		}
		if expected.status != "" && matched.status != expected.status {
			t.Errorf("%s sharee %s status changed from %q to %q during access modification", label, expected.href, expected.status, matched.status)
			return nil, fmt.Errorf("%s retained status differs", label)
		}
		statuses[strictHrefPath(expected.href)] = matched.status
	}
	return statuses, nil
}

func strictResourceSharingMutationVerify(ctx context.Context, t *harness.T, fixture *strictResourceSharingMutationFixture, objectBody []byte, operation, label string, want []strictResourceSharingMutationExpectation) (map[string]string, error) {
	body, err := strictResourceSharingMutationBody(fixture, operation)
	if err != nil {
		return nil, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPost, strings.TrimPrefix(fixture.base.calendar, "/"), body, map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	if err := strictResourceSharingMutationResponse(t, label+" POST", response); err != nil {
		return nil, err
	}
	state, err := strictResourceSharingMutationInviteState(ctx, t, fixture.base.calendar, label+" invite read-back")
	if err != nil {
		return nil, err
	}
	statuses, err := strictResourceSharingMutationExpect(t, label, state, want)
	if err != nil {
		return nil, err
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, fixture.base.object, label+" object read-back", objectBody, false); err != nil {
		return nil, err
	}
	return statuses, nil
}

func strictResourceSharingMutationProfileNotes(t *harness.T, fixture *strictResourceSharingMutationFixture) (int, int) {
	invitation := 0
	instant := 0
	for _, statuses := range []map[string]string{fixture.additionStatuses, fixture.readditionStatuses} {
		for _, principal := range fixture.base.principals[1:] {
			status := statuses[strictHrefPath(principal.principal)]
			switch status {
			case "invite-noresponse":
				invitation++
			case "invite-accepted":
				instant++
			}
			t.Notef("19l.3 %s initial/re-addition status for %s = %s", principal.name, principal.principal, status)
		}
	}
	return invitation, instant
}

func strictResourceSharingMutationRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil || t.Client3 == nil {
		return sharingUnsupported("second or third user is unavailable")
	}
	base := &strictResourceSharingEnforcementFixture{token: t.Fixtures.Namespace, controlAbsent: true}
	base.principals = []*strictResourceSharingEnforcementPrincipal{
		{name: "owner", cl: t.Client},
		{name: "second", cl: t.Client2},
		{name: "third", cl: t.Client3},
	}
	fixture := &strictResourceSharingMutationFixture{base: base}
	for _, principal := range base.principals {
		var err error
		principal.principal, err = strictResourceSharingEnforcementPrincipalPath(ctx, principal.cl)
		if err != nil {
			return strictResourceSharingMutationSetupError(t, err)
		}
		if principal.principal == "" {
			return sharingUnsupported(principal.name + " principal is unavailable")
		}
		principal.home, err = strictResourceSharingEnforcementHomePath(ctx, principal.cl, principal.principal)
		if err != nil {
			return strictResourceSharingMutationSetupError(t, err)
		}
		if principal.home == "" {
			return sharingUnsupported(principal.name + " calendar home is unavailable")
		}
		if err := strictResourceSharingMutationNotificationPath(ctx, t, principal); err != nil {
			return err
		}
		principal.originalHome, err = strictResourceSharingEnforcementHomeSnapshot(ctx, principal.cl, principal.home)
		if err != nil {
			return strictResourceSharingMutationSetupError(t, err)
		}
	}
	for i, principal := range base.principals {
		for j := 0; j < i; j++ {
			other := base.principals[j]
			if strictHrefPath(principal.principal) == strictHrefPath(other.principal) || strictHrefPath(principal.home) == strictHrefPath(other.home) {
				return sharingUnsupported("owner, second, and third principals and homes must be distinct")
			}
		}
	}
	if strictHrefPath(base.principals[0].principal) != strictHrefPath(t.Feats.CurrentPrincipal) || strictHrefPath(base.principals[0].home) != strictHrefPath(t.Feats.CalendarHome) {
		t.Errorf("19l.3 discovered owner principal or home differs from the discovery features")
		return fmt.Errorf("owner discovery features differ")
	}
	defer func() {
		if base.cleaned {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictResourceSharingEnforcementCleanup(cleanupCtx, t, base, "19l.3 deferred cleanup"); err != nil {
			t.Notef("19l.3 deferred cleanup: %v", err)
		}
	}()
	owner := base.principals[0]
	base.calendar = t.Fixtures.HomePath(owner.home, "strict-resource-sharing-mutation")
	if err := strictNotificationAbsent(ctx, t.Client, base.calendar); err != nil {
		return err
	}
	if err := t.Fixtures.MKCALENDAR(ctx, strings.TrimPrefix(base.calendar, "/"), "strict-resource-sharing-mutation", "VEVENT"); err != nil {
		return err
	}
	supported, available, err := strictResourceSharingOptions(ctx, t, t.Client, base.calendar, "19l.3 collection")
	if err != nil {
		return err
	}
	if !available || !supported {
		return sharingUnsupported("fresh collection does not advertise resource-sharing")
	}
	initial, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.calendar, "19l.3 initial owner collection", true)
	if err != nil {
		return strictResourceSharingMutationSetupError(t, err)
	}
	if err := strictResourceSharingMutationValidateOwner(t, fixture, initial); err != nil {
		return err
	}
	base.object = base.calendar + "/baseline.ics"
	if err := strictNotificationAbsent(ctx, t.Client, base.object); err != nil {
		return err
	}
	objectBody := icalEvent(t.Fixtures.Path("resource-sharing-mutation")+"@caldavtest.local", "20260404T090000Z", "20260404T100000Z", "Resource sharing mutation")
	t.Fixtures.Track(strings.TrimPrefix(base.object, "/"))
	created, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, strings.TrimPrefix(base.object, "/"), objectBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19l.3 baseline PUT", created)
	switch created.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusPreconditionFailed, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return fmt.Errorf("19l.3 baseline PUT returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status != http.StatusCreated {
		t.Errorf("19l.3 baseline PUT returned HTTP %d, want 201", created.Status)
		return fmt.Errorf("baseline PUT status differs")
	}
	if err := strictResourceSharingEnforcementReadObject(ctx, t, t.Client, base.object, "19l.3 baseline read-back", objectBody, false); err != nil {
		return err
	}
	initialObject, err := strictResourceSharingEnforcementResourceState(ctx, t, t.Client, base.object, "19l.3 initial owner object", false)
	if err != nil {
		return strictResourceSharingMutationSetupError(t, err)
	}
	if err := strictResourceSharingInitialAccess(t, "19l.3 owner object", initialObject.shareAccess, initialObject.accessFound); err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementEmptyInvite(t, "19l.3 owner object", initialObject.invite, initialObject.inviteFound); err != nil {
		return err
	}
	for _, principal := range base.principals {
		if principal.notifications == "" {
			continue
		}
		principal.notificationBaseline, err = strictSharingSchedulingCaptureNotifications(ctx, principal.cl, principal.notifications)
		if err != nil {
			return fmt.Errorf("19l.3 %s notification baseline: %w", principal.name, err)
		}
	}
	second := base.principals[1].principal
	third := base.principals[2].principal
	fixture.additionStatuses, err = strictResourceSharingMutationVerify(ctx, t, fixture, objectBody, "addition", "19l.3 addition", []strictResourceSharingMutationExpectation{
		{href: second, access: "read", initial: true},
		{href: third, access: "read-write", initial: true},
	})
	if err != nil {
		return err
	}
	_, err = strictResourceSharingMutationVerify(ctx, t, fixture, objectBody, "modification", "19l.3 modification", []strictResourceSharingMutationExpectation{
		{href: second, access: "read-write", status: fixture.additionStatuses[strictHrefPath(second)]},
		{href: third, access: "read", status: fixture.additionStatuses[strictHrefPath(third)]},
	})
	if err != nil {
		return err
	}
	_, err = strictResourceSharingMutationVerify(ctx, t, fixture, objectBody, "removal", "19l.3 removal", nil)
	if err != nil {
		return err
	}
	fixture.readditionStatuses, err = strictResourceSharingMutationVerify(ctx, t, fixture, objectBody, "readdition", "19l.3 re-addition", []strictResourceSharingMutationExpectation{
		{href: second, access: "read", initial: true},
		{href: third, access: "read-write", initial: true},
	})
	if err != nil {
		return err
	}
	_, err = strictResourceSharingMutationVerify(ctx, t, fixture, objectBody, "mixed", "19l.3 mixed modification and removal", []strictResourceSharingMutationExpectation{
		{href: second, access: "read-write", status: fixture.readditionStatuses[strictHrefPath(second)]},
	})
	if err != nil {
		return err
	}
	if err := strictResourceSharingEnforcementCleanup(ctx, t, base, "19l.3 explicit cleanup"); err != nil {
		return err
	}
	base.cleaned = true
	invitation, instant := strictResourceSharingMutationProfileNotes(t, fixture)
	t.Notef("19l.3 completed two-sharee addition/modification/removal/re-addition/mixed mutation checks with invitation statuses %d and instant statuses %d; notification/mount semantics and mixed-validity atomicity were not asserted", invitation, instant)
	return nil
}
