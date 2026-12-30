package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictSchedulingDenialEndpoints(state *strictSchedulingDenialMatrixState, profile strictSchedulingDenialProfile) (*strictSchedulingDenialEndpoint, bool, bool, string, string) {
	organizerFirst, organizer, attendee := strictSchedulingDenialDirection(state, profile)
	actor := state.second
	if profile.cell.collection == "inbox" && profile.cell.method == "REPLY" {
		actor = state.first
	}
	sourceFirst := organizerFirst
	if profile.cell.method == "REPLY" {
		sourceFirst = !organizerFirst
	}
	return actor, sourceFirst, organizerFirst, organizer, attendee
}

func strictSchedulingDenialSendKeys(cell strictSchedulingDenialCell) []strictACEvaluationKey {
	for _, candidate := range strictSchedulingDenialCells() {
		if candidate.collection == "outbox" && candidate.component == cell.component && candidate.method == cell.method {
			return candidate.allowed
		}
	}
	return nil
}

func strictSchedulingDenialEnsureSend(ctx context.Context, state *strictSchedulingDenialMatrixState, t *harness.T, profile strictSchedulingDenialProfile, actor *strictSchedulingDenialEndpoint, sourceFirst bool) (*strictSchedulingDenialACL, error) {
	owner, _, _ := strictSchedulingDenialEndpointState(state, sourceFirst)
	label := "19d.34e " + strictSchedulingDenialLabel(profile) + " send control"
	controller, err := strictSchedulingDenialNewACL(ctx, t, owner, actor, owner.outbox, false, label)
	if err != nil {
		return nil, err
	}
	keys := strictSchedulingDenialSendKeys(profile.cell)
	allowed := false
	for _, key := range keys {
		allowed = allowed || controller.baselineCurrent[key]
	}
	if allowed {
		return controller, nil
	}
	if err := controller.apply(ctx, t, []strictACEvaluationKey{strictSchedulingDenialBranch("outbox")}, label); err != nil {
		return controller, err
	}
	return controller, nil
}

func strictSchedulingDenialNormalizedBody(body []byte, statusName, statusAddress string) []byte {
	lines := ical.Unfold(string(body))
	output := make([]string, 0, len(lines))
	for _, line := range lines {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			output = append(output, line)
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		name := strings.ToUpper(strings.TrimSpace(nameAndParameters[0]))
		if dot := strings.LastIndex(name, "."); dot >= 0 {
			name = name[dot+1:]
		}
		if name == "DTSTAMP" || name == "SEQUENCE" {
			continue
		}
		parameters := make([]string, 0, len(nameAndParameters))
		parameters = append(parameters, nameAndParameters[0])
		propertyValue := strings.Join(parts[1:], ":")
		statusProperty := strings.EqualFold(name, statusName) && strings.EqualFold(strings.TrimSpace(propertyValue), strings.TrimSpace(statusAddress))
		for _, parameter := range nameAndParameters[1:] {
			parameterName, _, _ := strings.Cut(parameter, "=")
			if !statusProperty || !strings.EqualFold(strings.TrimSpace(parameterName), "SCHEDULE-STATUS") {
				parameters = append(parameters, parameter)
			}
		}
		output = append(output, strings.Join(parameters, ";")+":"+strings.Join(parts[1:], ":"))
	}
	return []byte(strings.Join(output, "\r\n"))
}

func strictSchedulingDenialVerifyOperation(t *harness.T, state *strictSchedulingDenialMatrixState, profile strictSchedulingDenialProfile, fixture *strictSchedulingDenialFixture, response *client.Response, after strictEntryPointState, diff strictEntryPointStateDiff) error {
	label := "19d.34e " + strictSchedulingDenialLabel(profile)
	actor, sourceFirst, _, organizer, attendee := strictSchedulingDenialEndpoints(state, profile)
	valid := strictEntryPointExpectMembership(t, label, diff)
	_, _, path := strictSchedulingDenialTarget(state, profile)
	if profile.cell.collection == "outbox" {
		if err := strictSchedulingDenialTopLevel(response, actor.client, path, profile.cell.allowed); err != nil {
			if !errors.Is(err, fixtures.ErrUnsupported) {
				t.Errorf("%s: %v", label, err)
			}
			return err
		}
		valid = strictEntryPointExpectUnchanged(t, label, diff) && valid
		if !valid {
			return fmt.Errorf("%s outbox denial changed state", label)
		}
		return nil
	}
	if profile.cell.component == "VFREEBUSY" {
		if err := strictSchedulingDenialFreeBusy(response, actor.client, attendee, path, profile.cell.allowed); err != nil {
			if !errors.Is(err, fixtures.ErrUnsupported) {
				t.Errorf("%s: %v", label, err)
			}
			return err
		}
		valid = strictEntryPointExpectUnchanged(t, label, diff) && valid
		if !valid {
			return fmt.Errorf("%s free-busy denial changed state", label)
		}
		return nil
	}
	switch profile.cell.method {
	case "REQUEST":
		valid = strictSchedulingDenialExpectStatus(t, label, response, http.StatusCreated) && valid
	case "ADD", "REPLY", "CANCEL":
		valid = strictSchedulingDenialExpectStatus(t, label, response, http.StatusOK, http.StatusNoContent) && valid
	}
	sourceDiff := diff.second
	recipientDiff := diff.first
	sourceSnapshot := after.second
	if sourceFirst {
		sourceDiff = diff.first
		recipientDiff = diff.second
		sourceSnapshot = after.first
	}
	effect := strictSchedulingMatrixChanged
	expectedPath := fixture.sourcePath
	switch profile.cell.method {
	case "REQUEST":
		effect = strictSchedulingMatrixAdded
	case "REPLY":
		expectedPath = fixture.deliveredPath
	case "CANCEL":
		effect = strictSchedulingMatrixRemoved
	}
	href, ok := strictEntryPointEffectHref(t, label+" source calendar", sourceDiff.calendar, effect)
	valid = ok && strictDefaultCalendarHref(href) == strictDefaultCalendarHref(expectedPath) && valid
	_, ok = strictEntryPointEffectHref(t, label+" recipient calendar", recipientDiff.calendar, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" source inbox", sourceDiff.inbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" recipient inbox", recipientDiff.inbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" source outbox", sourceDiff.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" recipient outbox", recipientDiff.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	if profile.cell.method == "CANCEL" {
		if !valid {
			return fmt.Errorf("%s cancel denial verification failed", label)
		}
		return nil
	}
	body := sourceSnapshot.calendars[href]
	statusName := "ATTENDEE"
	statusAddress := attendee
	if profile.cell.method == "REPLY" {
		statusName = "ORGANIZER"
		statusAddress = organizer
	}
	valid = strictSchedulingMatrixVerifyStored(t, label+" source", body, profile.cell.component, fixture.uid, organizer, attendee, 1) && valid
	if !ical.EqualUnordered(strictSchedulingDenialNormalizedBody(fixture.operationBody, statusName, statusAddress), strictSchedulingDenialNormalizedBody(body, statusName, statusAddress)) {
		t.Errorf("%s: source changed beyond the requested operation and server-managed scheduling fields", label)
		valid = false
	}
	valid = strictSchedulingMatrixExpectStatus(t, label+" delivery status", body, profile.cell.component, statusName, statusAddress, []string{"3.8"}, false) && valid
	if profile.cell.method == "ADD" {
		valid = strictSchedulingMatrixExpectParameter(t, label+" source agent", body, profile.cell.component, "ATTENDEE", attendee, "SCHEDULE-AGENT", "SERVER") && valid
	}
	if profile.cell.method == "REPLY" {
		valid = strictSchedulingMatrixExpectParameter(t, label+" source PARTSTAT", body, profile.cell.component, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED") && valid
	}
	if !valid {
		return fmt.Errorf("%s delivery denial verification failed", label)
	}
	return nil
}

func strictSchedulingDenialADDMethod(ctx context.Context, state *strictSchedulingDenialMatrixState, t *harness.T, profile strictSchedulingDenialProfile) (method string, resultErr error) {
	firstMark := len(state.firstTracker.paths)
	secondMark := len(state.secondTracker.paths)
	before, err := strictSchedulingDenialTargetedSnapshot(ctx, state)
	if err != nil {
		return "", err
	}
	label := "19d.34e " + strictSchedulingDenialLabel(profile) + " ADD method control"
	var controller *strictSchedulingDenialACL
	var sendController *strictSchedulingDenialACL
	defer func() {
		if controller != nil {
			if err := controller.restore(ctx, t, label+" ACL cleanup"); err != nil {
				if resultErr == nil {
					resultErr = err
				} else {
					t.Errorf("%s ACL cleanup: %v", label, err)
				}
			}
		}
		if sendController != nil {
			if err := sendController.restore(ctx, t, label+" send cleanup"); err != nil {
				if resultErr == nil {
					resultErr = err
				} else {
					t.Errorf("%s send cleanup: %v", label, err)
				}
			}
		}
		if err := state.cleanupProfile(ctx, t, before, firstMark, secondMark, label); err != nil {
			if resultErr == nil {
				resultErr = err
			} else {
				t.Errorf("%s cleanup: %v", label, err)
			}
		}
	}()
	actor, sourceFirst, organizerFirst, organizer, attendee := strictSchedulingDenialEndpoints(state, profile)
	owner, grantee, path := strictSchedulingDenialTarget(state, profile)
	controller, err = strictSchedulingDenialNewACL(ctx, t, owner, grantee, path, true, label)
	if err != nil {
		return "", err
	}
	if profile.cell.collection == "inbox" {
		sendController, err = strictSchedulingDenialEnsureSend(ctx, state, t, profile, actor, sourceFirst)
		if err != nil {
			return "", err
		}
	}
	fixture, err := state.createBaseline(ctx, t, profile.cell.component, organizer, attendee, organizerFirst, "CLIENT")
	if err != nil {
		return "", err
	}
	if err := controller.apply(ctx, t, []strictACEvaluationKey{profile.cell.allowed[0]}, label+" allowed grant"); err != nil {
		return "", err
	}
	body, err := strictForceSendSetParameter(fixture.sourceBody, "ATTENDEE", attendee, "SCHEDULE-AGENT", "SERVER")
	if err != nil {
		return "", err
	}
	response, _, after, diff, err := strictSchedulingDenialCapture(ctx, state, t, func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, actor.client, fixture.sourcePath, body)
	})
	if err != nil {
		return "", err
	}
	valid := strictSchedulingDenialExpectStatus(t, label, response, http.StatusOK, http.StatusNoContent)
	valid = strictEntryPointExpectMembership(t, label, diff) && valid
	sourceDiff := diff.second
	recipientDiff := diff.first
	recipientSnapshot := after.first
	if sourceFirst {
		sourceDiff = diff.first
		recipientDiff = diff.second
		recipientSnapshot = after.second
	}
	href, ok := strictEntryPointEffectHref(t, label+" source calendar", sourceDiff.calendar, strictSchedulingMatrixChanged)
	valid = ok && strictDefaultCalendarHref(href) == strictDefaultCalendarHref(fixture.sourcePath) && valid
	_, ok = strictEntryPointEffectHref(t, label+" recipient calendar", recipientDiff.calendar, strictSchedulingMatrixAdded)
	valid = ok && valid
	messageHref, ok := strictEntryPointAdditionHref(t, label+" recipient inbox", recipientDiff.inbox, 1)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" source inbox", sourceDiff.inbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" source outbox", sourceDiff.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" recipient outbox", recipientDiff.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	if messageHref != "" {
		method = strictSchedulingMatrixVerifyMessage(t, label+" message", recipientSnapshot.inbox[messageHref], profile.cell.component, fixture.uid, organizer, attendee, []string{"REQUEST", "ADD"}, "")
		valid = method != "" && valid
	}
	if !valid {
		return "", fmt.Errorf("%s failed", label)
	}
	return method, nil
}

func (s *strictSchedulingDenialMatrixState) runProfile(ctx context.Context, t *harness.T, profile strictSchedulingDenialProfile) (result error) {
	if profile.cell.method == "ADD" {
		method, err := strictSchedulingDenialADDMethod(ctx, s, t, profile)
		if err != nil {
			return err
		}
		if method != "ADD" {
			return strictACEvaluationSkipf("19d.34e %s server generated %s instead of ADD", strictSchedulingDenialLabel(profile), method)
		}
	}
	firstMark := len(s.firstTracker.paths)
	secondMark := len(s.secondTracker.paths)
	cleanupBefore, err := strictSchedulingDenialTargetedSnapshot(ctx, s)
	if err != nil {
		return err
	}
	label := "19d.34e " + strictSchedulingDenialLabel(profile)
	var controller *strictSchedulingDenialACL
	var sendController *strictSchedulingDenialACL
	defer func() {
		if controller != nil {
			if err := controller.restore(ctx, t, label+" ACL cleanup"); err != nil {
				if result == nil {
					result = err
				} else {
					t.Errorf("%s ACL cleanup: %v", label, err)
				}
			}
		}
		if sendController != nil {
			if err := sendController.restore(ctx, t, label+" send control cleanup"); err != nil {
				if result == nil {
					result = err
				} else {
					t.Errorf("%s send control cleanup: %v", label, err)
				}
			}
		}
		if err := s.cleanupProfile(ctx, t, cleanupBefore, firstMark, secondMark, label); err != nil {
			if result == nil {
				result = err
			} else {
				t.Errorf("%s profile cleanup: %v", label, err)
			}
		}
	}()
	owner, grantee, path := strictSchedulingDenialTarget(s, profile)
	controller, err = strictSchedulingDenialNewACL(ctx, t, owner, grantee, path, true, label)
	if err != nil {
		return err
	}
	actor, sourceFirst, organizerFirst, organizer, attendee := strictSchedulingDenialEndpoints(s, profile)
	if profile.cell.collection == "inbox" {
		sendController, err = strictSchedulingDenialEnsureSend(ctx, s, t, profile, actor, sourceFirst)
		if err != nil {
			return err
		}
	}
	fixture := &strictSchedulingDenialFixture{component: profile.cell.component, organizer: organizer, attendee: attendee}
	if profile.cell.component != "VFREEBUSY" && profile.cell.method != "REQUEST" {
		agent := "SERVER"
		if profile.cell.method == "ADD" {
			agent = "CLIENT"
		}
		fixture, err = s.createBaseline(ctx, t, profile.cell.component, organizer, attendee, organizerFirst, agent)
		if err != nil {
			return err
		}
	}
	if profile.cell.component == "VFREEBUSY" {
		fixture.uid = fmt.Sprintf("strict-denial-freebusy-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	}
	if err := controller.apply(ctx, t, profile.cell.unrelated, label+" denied grant"); err != nil {
		return err
	}
	for _, key := range profile.cell.allowed {
		if controller.current[key] {
			t.Errorf("%s denied control retains %s", label, key.local)
			return fmt.Errorf("%s denied control retains %s", label, key.local)
		}
	}
	for _, key := range profile.cell.unrelated {
		if !controller.current[key] {
			t.Errorf("%s unrelated control lacks %s", label, key.local)
			return fmt.Errorf("%s unrelated control lacks %s", label, key.local)
		}
	}
	source, sourceEntry, sourceCalendar := strictSchedulingDenialEndpointState(s, sourceFirst)
	operation := func() (*client.Response, error) { return nil, fmt.Errorf("missing operation") }
	if profile.cell.component == "VFREEBUSY" {
		fixture.operationBody = strictSchedulingMatrixFreeBusyRequest(fixture.uid, organizer, attendee)
		operation = func() (*client.Response, error) {
			return actor.client.Do(ctx, client.Request{Method: "POST", Path: strictDefaultCalendarRequestPath(source.outbox), Body: fixture.operationBody, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
		}
	} else {
		switch profile.cell.method {
		case "REQUEST":
			fixture.uid = fmt.Sprintf("strict-denial-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
			fixture.sourcePath = fixtures.JoinPath(sourceCalendar, fmt.Sprintf("request-%x.ics", t.Fixtures.RNG().Uint64()))
			sourceEntry.track(fixture.sourcePath)
			fixture.operationBody = strictSchedulingMatrixSourceBody(profile.cell.component, fixture.uid, organizer, attendee, "Denial request")
			operation = func() (*client.Response, error) {
				return strictSchedulingMatrixPut(ctx, actor.client, fixture.sourcePath, fixture.operationBody)
			}
		case "ADD":
			fixture.operationBody, err = strictForceSendSetParameter(fixture.sourceBody, "ATTENDEE", attendee, "SCHEDULE-AGENT", "SERVER")
			operation = func() (*client.Response, error) {
				return strictSchedulingMatrixPut(ctx, actor.client, fixture.sourcePath, fixture.operationBody)
			}
		case "CANCEL":
			fixture.operationBody = fixture.sourceBody
			operation = func() (*client.Response, error) {
				return strictSchedulingMatrixDelete(ctx, actor.client, fixture.sourcePath)
			}
		case "REPLY":
			fixture.operationBody, err = strictForceSendSetParameter(fixture.deliveredBody, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED")
			operation = func() (*client.Response, error) {
				return strictSchedulingMatrixPut(ctx, actor.client, fixture.deliveredPath, fixture.operationBody)
			}
		}
		if err != nil {
			return err
		}
	}
	response, _, after, diff, err := strictSchedulingDenialCapture(ctx, s, t, operation)
	if err != nil {
		return err
	}
	if err := strictSchedulingDenialVerifyOperation(t, s, profile, fixture, response, after, diff); err != nil {
		if errors.Is(err, fixtures.ErrUnsupported) {
			return strictACEvaluationSkipf("%s response required cross-origin resolution: %v", label, err)
		}
		return err
	}
	return nil
}
