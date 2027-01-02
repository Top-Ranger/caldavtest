package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPrivateEventsNonPublicFixture struct {
	calendar        string
	collection      string
	secondPrincipal string
	expectedACL     []string
	privileges      strictPrivateEventsPublicPrivileges
}

func strictPrivateEventsNonPublicSetupLabel(ctx context.Context, t *harness.T, label, calendarName string) (strictPrivateEventsNonPublicFixture, error) {
	fixture := strictPrivateEventsNonPublicFixture{}
	if t.Client2 == nil {
		return fixture, fmt.Errorf(label+" second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	fixture.calendar = mkCal(ctx, t, calendarName, "VEVENT")
	fixture.collection = "/" + fixture.calendar
	secondPrincipal, err := strictPrivateEventsPublicSecondPrincipal(ctx, t, label)
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	initial, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, fixture.collection, label+" owner and ACL baseline", "<D:owner/>", "<D:acl/>")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	owner, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "owner", label+" DAV:owner")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	acl, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "acl", label+" DAV:acl baseline")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	ownerHrefs := strictXMLHrefs(owner)
	if len(ownerHrefs) != 1 {
		return fixture, strictPrivateEventsFailure(t, label+" DAV:owner href count = %d, want 1", len(ownerHrefs))
	}
	ownerPrincipal, err := strictSharingResolvePath(t.Client, fixture.collection, ownerHrefs[0])
	if err != nil {
		return fixture, err
	}
	currentPrincipal, err := strictSharingResolvePath(t.Client, "/", t.Feats.CurrentPrincipal)
	if err != nil {
		return fixture, err
	}
	if ownerPrincipal != currentPrincipal {
		return fixture, strictPrivateEventsFailure(t, label+" fixture owner = %s, current principal = %s", ownerPrincipal, currentPrincipal)
	}
	if secondPrincipal == ownerPrincipal {
		return fixture, strictPrivateEventsFailure(t, "%s second user is the fixture owner", label)
	}
	aclBody, expectedACL, err := strictPrivateEventsPublicACLRequest(acl, secondPrincipal)
	if err != nil {
		t.Errorf(label+" could not construct the ACL grant: %v", err)
		return fixture, err
	}
	aclResponse, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(fixture.collection, "/"), aclBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return fixture, err
	}
	t.Notef(label+" ACL grant returned HTTP %d", aclResponse.Status)
	if aclResponse.Status == http.StatusForbidden || aclResponse.Status == http.StatusMethodNotAllowed || aclResponse.Status == http.StatusConflict || aclResponse.Status == http.StatusNotImplemented {
		return fixture, fmt.Errorf(label+" ACL fixture returned HTTP %d: %w", aclResponse.Status, fixtures.ErrUnsupported)
	}
	if aclResponse.Status != http.StatusOK && aclResponse.Status != http.StatusNoContent {
		return fixture, strictPrivateEventsFailure(t, label+" ACL grant returned HTTP %d", aclResponse.Status)
	}
	if err := strictPrivateEventsPublicExpectACL(ctx, t, fixture.collection, label+" ACL grant read-back", expectedACL); err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	privileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, fixture.collection, label+" second-user baseline privileges")
	if err != nil {
		return fixture, strictPrivateEventsPublicSetupError(err)
	}
	read, write := strictPrivateEventsPublicEffective(privileges)
	if !read || !write {
		return fixture, strictPrivateEventsFailure(t, "%s ACL grant did not provide effective read and write privileges", label)
	}
	fixture.secondPrincipal = secondPrincipal
	fixture.expectedACL = expectedACL
	fixture.privileges = privileges
	return fixture, nil
}

func strictPrivateEventsNonPublicSetup(ctx context.Context, t *harness.T) (strictPrivateEventsNonPublicFixture, error) {
	return strictPrivateEventsNonPublicSetupLabel(ctx, t, "19j.3", "strict-private-events-non-public")
}

func strictPrivateEventsAccessValueDocument(baseline []byte, uid, value string) ([]byte, error) {
	lines := []string{}
	for _, line := range ical.Unfold(string(baseline)) {
		if line == "" {
			continue
		}
		name, left, _, ok := strictPrivateEventsProperty(line)
		if ok && name == "UID" {
			line = left + ":" + uid
		}
		lines = append(lines, line)
	}
	access := strictPrivateEventsTopLevelAccess(lines)
	if access < 0 {
		return nil, fmt.Errorf("baseline has no top-level access property")
	}
	lines[access] = strictPrivateEventsReplaceAccessValue(lines[access], value)
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	occurrences, err := strictPrivateEventsAccessOccurrences(body)
	if err != nil {
		return nil, err
	}
	if len(occurrences) != 1 || occurrences[0].path != "VCALENDAR" || occurrences[0].value != value {
		return nil, fmt.Errorf("constructed access value document has the wrong shape")
	}
	uids := 0
	for _, line := range lines {
		name, _, existing, ok := strictPrivateEventsProperty(line)
		if ok && name == "UID" {
			uids++
			if existing != uid {
				return nil, fmt.Errorf("constructed access value document changed UID to %s", existing)
			}
		}
	}
	if uids == 0 {
		return nil, fmt.Errorf("constructed access value document has no UID")
	}
	return body, nil
}

func strictPrivateEventsNonPublicAttempt(ctx context.Context, t *harness.T, fixture strictPrivateEventsNonPublicFixture, target string, body, baseline []byte, baselineAbsolute, mode, label string) error {
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodPut, target, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	valid := strictNon2xx(t, label, response)
	if strictExpectPrecondition(t, label, response.Body, calendarserverNS, "valid-access-restriction-change") == nil {
		valid = false
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, baselineAbsolute, baseline, "PUBLIC", label+" baseline read-back"); err != nil {
		valid = false
	}
	if mode == "create" {
		if err := strictNotificationAbsent(ctx, t.Client, target); err != nil {
			t.Errorf("%s attempted creation remains accessible: %v", label, err)
			valid = false
		}
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.collection, label+" state", fixture.expectedACL, fixture.privileges); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s rejection or state preservation failed", label)
	}
	return nil
}

func strictPrivateEventsNonPublicControl(ctx context.Context, t *harness.T, fixture strictPrivateEventsNonPublicFixture, target string, body []byte, label string) error {
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodPut, target, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("%s returned HTTP %d", label, response.Status)
	valid := true
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s returned HTTP %d, want successful PUBLIC store", label, response.Status)
		valid = false
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, target, body, "PUBLIC", label+" owner read-back"); err != nil {
		valid = false
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.collection, label+" state", fixture.expectedACL, fixture.privileges); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s PUBLIC control failed", label)
	}
	return nil
}

func strictPrivateEventsNonPublicRun(ctx context.Context, t *harness.T) error {
	fixture, err := strictPrivateEventsNonPublicSetup(ctx, t)
	if err != nil {
		return err
	}
	baselinePath := fixture.calendar + "/access-baseline.ics"
	baselineAbsolute := "/" + baselinePath
	if err := strictNotificationAbsent(ctx, t.Client, baselineAbsolute); err != nil {
		return err
	}
	baselineUID := t.Fixtures.Path("private-events-non-public-baseline") + "@caldavtest.local"
	baseline := strictPrivateEventsDocument(baselineUID, "PUBLIC")
	t.Fixtures.Track(baselinePath)
	created, err := t.Fixtures.Request(ctx, http.MethodPut, baselinePath, baseline, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("19j.3 owner PUBLIC baseline PUT returned HTTP %d", created.Status)
	if created.Status == http.StatusForbidden || created.Status == http.StatusMethodNotAllowed || created.Status == http.StatusConflict || created.Status == http.StatusPreconditionFailed {
		return fmt.Errorf("19j.3 baseline fixture returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status < 200 || created.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.3 owner PUBLIC baseline PUT returned HTTP %d", created.Status)
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, baselineAbsolute, baseline, "PUBLIC", "19j.3 owner PUBLIC baseline"); err != nil {
		return err
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, fixture.collection, "19j.3 after owner PUBLIC baseline", fixture.expectedACL, fixture.privileges); err != nil {
		return err
	}
	controlPath := fixture.calendar + "/public-control.ics"
	controlAbsolute := "/" + controlPath
	if err := strictNotificationAbsent(ctx, t.Client, controlAbsolute); err != nil {
		return err
	}
	controlUID := t.Fixtures.Path("private-events-public-control") + "@caldavtest.local"
	controlBody, err := strictPrivateEventsAccessValueDocument(baseline, controlUID, "PUBLIC")
	if err != nil {
		return err
	}
	t.Fixtures.Track(controlPath)
	if err := strictPrivateEventsNonPublicControl(ctx, t, fixture, controlAbsolute, controlBody, "19j.3 non-owner PUBLIC create control"); err != nil {
		return err
	}
	for _, value := range []string{"PRIVATE", "CONFIDENTIAL", "RESTRICTED"} {
		for _, mode := range []string{"overwrite", "create"} {
			target := baselineAbsolute
			uid := baselineUID
			if mode == "create" {
				target = "/" + fixture.calendar + "/denied-" + strings.ToLower(value) + ".ics"
				uid = t.Fixtures.Path("private-events-denied-"+strings.ToLower(value)) + "@caldavtest.local"
				if err := strictNotificationAbsent(ctx, t.Client, target); err != nil {
					return err
				}
				t.Fixtures.Track(strings.TrimPrefix(target, "/"))
			}
			body, err := strictPrivateEventsAccessValueDocument(baseline, uid, value)
			if err != nil {
				t.Errorf("19j.3 could not construct %s %s: %v", value, mode, err)
				return err
			}
			label := "19j.3 non-owner " + value + " " + mode
			if err := strictPrivateEventsNonPublicAttempt(ctx, t, fixture, target, body, baseline, baselineAbsolute, mode, label); err != nil {
				return err
			}
		}
	}
	updatedControl := []byte(strings.Replace(string(controlBody), "\r\nEND:VEVENT", "\r\nX-PUBLIC-CONTROL:after-denials\r\nEND:VEVENT", 1))
	if !strings.Contains(string(updatedControl), "X-PUBLIC-CONTROL:after-denials") {
		return fmt.Errorf("19j.3 could not construct the final PUBLIC control marker")
	}
	if err := strictPrivateEventsNonPublicControl(ctx, t, fixture, controlAbsolute, updatedControl, "19j.3 final non-owner PUBLIC overwrite control"); err != nil {
		return err
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, baselineAbsolute, baseline, "PUBLIC", "19j.3 final PUBLIC baseline"); err != nil {
		return err
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, fixture.collection)
	if err != nil {
		return err
	}
	if len(members) != 2 || !members[baselineAbsolute] || !members[controlAbsolute] {
		t.Errorf("19j.3 final membership = %v, want baseline and PUBLIC control", members)
		return fmt.Errorf("19j.3 final membership differs")
	}
	t.Notef("19j.3 completed PRIVATE, CONFIDENTIAL, and RESTRICTED non-owner overwrite/create denials with exact precondition, preserved PUBLIC state and ACLs, and successful PUBLIC controls")
	return nil
}

func strictPrivateEventsNonPublicCase() harness.Case {
	return harness.Case{
		ID: "19j.3-non-owner-non-public", Group: "private-events", Kind: harness.Negative,
		Requires: []string{"calendar-access", "calendarserver-private-events", "acl"}, RequiresFunc: strictPrivateEventsPublicRequired,
		SkipDetail: "calendar access, ACL, second user, current principal, or calendarserver-private-events not advertised",
		Run:        strictPrivateEventsNonPublicRun,
	}
}
