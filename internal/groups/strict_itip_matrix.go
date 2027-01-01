package groups

import (
	"context"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictITIPMatrixCaseID = "19e.17-itip-method-component-matrix"

type strictITIPRunState struct {
	endpoints          *strictEntryPointEndpoints
	firstTracker       *strictEntryPointTracker
	secondTracker      *strictEntryPointTracker
	initial            strictEntryPointState
	generalAccept      int
	generalRefuse      int
	generalControlUIDs map[string]bool
	generalProbes      int
	freeBusyProbes     int
	implicitProbes     int
	serial             int
}

func strictITIPResetObjects(ctx context.Context, t *harness.T, state *strictITIPRunState, preserve map[string]bool) {
	strictEntryPointResetObjects(ctx, t, state.firstTracker, state.secondTracker, preserve, "19e.17")
}

func strictITIPPost(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, body []byte) (*client.Response, error) {
	return t.Client.Do(ctx, client.Request{Method: "POST", Path: endpoints.first.outbox, Body: body, NoRedirect: true, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
}

func strictITIPAllowAdditions(t *harness.T, label string, diff strictEntryPointStateDiff) bool {
	valid := true
	for _, check := range []struct {
		label string
		diff  strictEntryPointEndpointDiff
	}{{"first user", diff.first}, {"second user", diff.second}} {
		for _, objects := range []struct {
			name    string
			changes strictForceSendChanges
		}{{"calendar", check.diff.calendar}, {"inbox", check.diff.inbox}, {"outbox", check.diff.outbox}} {
			if len(objects.changes.changed) != 0 || len(objects.changes.removed) != 0 {
				t.Errorf("%s %s %s changed preexisting objects: changed=%q removed=%q", label, check.label, objects.name, objects.changes.changed, objects.changes.removed)
				valid = false
			}
		}
		if check.diff.membersChanged || check.diff.defaultChanged {
			t.Errorf("%s %s changed collection or default-calendar state", label, check.label)
			valid = false
		}
	}
	return valid
}

func strictITIPGeneralControl(ctx context.Context, t *harness.T, state *strictITIPRunState, label string, body []byte) (bool, error) {
	defer strictITIPResetObjects(ctx, t, state, nil)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return strictITIPPost(ctx, t, state.endpoints, body)
	})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label, resp)
	if resp.Status >= 200 && resp.Status < 300 {
		if !strictITIPAllowAdditions(t, label, diff) {
			return false, fmt.Errorf("%s changed preexisting state", label)
		}
		uids := strictICalProperties(body, "UID")
		if len(uids) != 0 {
			uid := uids[0].Value
			if state.generalControlUIDs[uid] {
				t.Errorf("%s reuses accepted control UID %q", label, uid)
				return false, fmt.Errorf("%s reused an accepted control UID", label)
			}
			if state.generalControlUIDs == nil {
				state.generalControlUIDs = map[string]bool{}
			}
			state.generalControlUIDs[uid] = true
		}
		state.generalAccept++
		return true, nil
	}
	if !strictEntryPointClean(diff) {
		strictEntryPointExpectUnchanged(t, label+" refused control", diff)
		return false, fmt.Errorf("%s refusal changed state", label)
	}
	state.generalRefuse++
	t.Notef("%s: general POST profile skipped after unchanged HTTP %d refusal", label, resp.Status)
	return false, nil
}

func strictITIPGeneralRejection(ctx context.Context, t *harness.T, state *strictITIPRunState, label string, body []byte) error {
	defer strictITIPResetObjects(ctx, t, state, nil)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return strictITIPPost(ctx, t, state.endpoints, body)
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, resp)
	state.generalProbes++
	valid := strictEntryPointExpectUnchanged(t, label, diff)
	if resp.Status < 400 || resp.Status > 599 {
		t.Errorf("%s: HTTP %d, want a 4xx/5xx rejection without an invented precondition", label, resp.Status)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s rejection or state verification failed", label)
	}
	return nil
}

func strictITIPGeneralAddresses(method, first, second string) (string, string) {
	switch method {
	case "REPLY", "COUNTER", "REFRESH":
		return second, first
	default:
		return first, second
	}
}

func strictITIPRunGeneral(ctx context.Context, t *harness.T, state *strictITIPRunState, first, second string) error {
	tables, err := strictITIPTables()
	if err != nil {
		return err
	}
	for tableIndex, table := range tables {
		organizer, attendee := strictITIPGeneralAddresses(table.Method, first, second)
		uid := fmt.Sprintf("urn:caldavtest:itip:general:%d:%x", tableIndex, t.Fixtures.RNG().Uint64())
		base, err := strictITIPBuildBase(table, uid, organizer, attendee)
		if err != nil {
			return err
		}
		label := "19e.17 general " + table.Component + " " + table.Method
		accepted, err := strictITIPGeneralControl(ctx, t, state, label+" base control", strictITIPSerialize(base))
		if err != nil {
			return err
		}
		if !accepted {
			continue
		}
		for _, mutation := range strictITIPMutations(table) {
			if mutation.Extended != 0 {
				continue
			}
			body, err := strictITIPMutationBody(table, mutation, uid+"-base", organizer, attendee)
			if err != nil {
				return fmt.Errorf("%s %s: %w", label, mutation.Name, err)
			}
			if err := strictITIPGeneralRejection(ctx, t, state, label+" "+mutation.Name, body); err != nil {
				return err
			}
		}
		for variant := 1; variant <= 2; variant++ {
			extendedUID := fmt.Sprintf("%s-extended-%d", uid, variant)
			extended, err := strictITIPBuildExtended(table, extendedUID, organizer, attendee, variant == 2)
			if err != nil {
				return err
			}
			extendedAccepted, err := strictITIPGeneralControl(ctx, t, state, fmt.Sprintf("%s extended-%d control", label, variant), strictITIPSerialize(extended))
			if err != nil {
				return err
			}
			if !extendedAccepted {
				continue
			}
			for _, mutation := range strictITIPMutations(table) {
				if mutation.Extended != variant {
					continue
				}
				body, err := strictITIPMutationBody(table, mutation, extendedUID, organizer, attendee)
				if err != nil {
					return fmt.Errorf("%s %s: %w", label, mutation.Name, err)
				}
				if err := strictITIPGeneralRejection(ctx, t, state, label+" "+mutation.Name, body); err != nil {
					return err
				}
			}
		}
	}
	if state.generalAccept != 0 {
		for _, component := range strictITIPComponents {
			for _, method := range strictITIPMethods {
				if _, err := strictITIPTableFor(component, method); err == nil {
					continue
				}
				organizer, attendee := strictITIPGeneralAddresses(method, first, second)
				uid := fmt.Sprintf("urn:caldavtest:itip:invalid-cell:%s:%s:%x", component, method, t.Fixtures.RNG().Uint64())
				body, err := strictITIPCellBody(component, method, uid, organizer, attendee)
				if err != nil {
					return err
				}
				if err := strictITIPGeneralRejection(ctx, t, state, "19e.17 general invalid cell "+component+" "+method, body); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func strictITIPFreeBusyControlDiff(t *harness.T, label string, diff strictEntryPointStateDiff) bool {
	valid := true
	for _, check := range []struct {
		label string
		diff  strictEntryPointEndpointDiff
	}{{"first user", diff.first}, {"second user", diff.second}} {
		for _, objects := range []struct {
			name    string
			changes strictForceSendChanges
		}{{"calendar", check.diff.calendar}, {"outbox", check.diff.outbox}} {
			if !strictImplicitFailureNoChanges(t, label+" "+check.label+" "+objects.name, objects.changes) {
				valid = false
			}
		}
		if len(check.diff.inbox.changed) != 0 || len(check.diff.inbox.removed) != 0 {
			t.Errorf("%s %s inbox changed preexisting objects", label, check.label)
			valid = false
		}
		if check.diff.membersChanged || check.diff.defaultChanged {
			t.Errorf("%s %s changed collection or default-calendar state", label, check.label)
			valid = false
		}
	}
	return valid
}

func strictITIPFreeBusyControl(ctx context.Context, t *harness.T, state *strictITIPRunState, label, uid, organizer, attendee string, body []byte) (bool, error) {
	defer strictITIPResetObjects(ctx, t, state, nil)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return strictITIPPost(ctx, t, state.endpoints, body)
	})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label, resp)
	if resp.Status != 200 {
		if !strictEntryPointClean(diff) {
			strictEntryPointExpectUnchanged(t, label+" refused control", diff)
			return false, fmt.Errorf("%s refusal changed state", label)
		}
		t.Notef("%s: free-busy profile skipped after unchanged HTTP %d refusal", label, resp.Status)
		return false, nil
	}
	if !strictITIPFreeBusyControlDiff(t, label, diff) {
		return false, fmt.Errorf("%s changed calendar or preexisting state", label)
	}
	if !strictFreeBusyVerifyControl(t, label, resp, uid, organizer, attendee) {
		return false, fmt.Errorf("%s returned an invalid schedule response", label)
	}
	return true, nil
}

func strictITIPFreeBusyRejection(ctx context.Context, t *harness.T, state *strictITIPRunState, label string, body []byte) error {
	defer strictITIPResetObjects(ctx, t, state, nil)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return strictITIPPost(ctx, t, state.endpoints, body)
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, resp)
	state.freeBusyProbes++
	valid := strictEntryPointExpectUnchanged(t, label, diff)
	valid = strictExpectError(t, label+" rejection", resp, 400, caldavNamespace, "valid-scheduling-message") && valid
	if resp.Status != 400 {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s rejection or state verification failed", label)
	}
	return nil
}

func strictITIPFreeBusyExtendedBody(table strictITIPTable, uid, organizer, attendee string) ([]byte, error) {
	root, err := strictITIPParse(strictFreeBusyRequestBody(uid, organizer, attendee))
	if err != nil {
		return nil, err
	}
	for _, rule := range []strictITIPRule{{Path: "CALSCALE", Kind: "P"}, {Path: "VFREEBUSY/COMMENT", Kind: "P"}, {Path: "VFREEBUSY/CONTACT", Kind: "P"}, {Path: "VFREEBUSY/X-PROPERTY", Kind: "P"}} {
		if err := strictITIPAdd(root, rule, strictITIPTemplateFor(table, rule, uid, organizer, attendee, false)); err != nil {
			return nil, err
		}
	}
	if violations := strictITIPValidate(root, table); len(violations) != 0 {
		return nil, fmt.Errorf("free-busy extended control violations: %v", violations)
	}
	return strictITIPSerialize(root), nil
}

func strictITIPRunFreeBusy(ctx context.Context, t *harness.T, state *strictITIPRunState, organizer, attendee string) error {
	uid := fmt.Sprintf("urn:caldavtest:itip:freebusy:control:%x", t.Fixtures.RNG().Uint64())
	control := strictFreeBusyRequestBody(uid, organizer, attendee)
	accepted, err := strictITIPFreeBusyControl(ctx, t, state, "19e.17 free-busy base control", uid, organizer, attendee, control)
	if err != nil {
		return err
	}
	if !accepted {
		return nil
	}
	table, err := strictITIPTableFor("VFREEBUSY", "REQUEST")
	if err != nil {
		return err
	}
	extendedUID := uid + "-extended"
	extendedBody, err := strictITIPFreeBusyExtendedBody(table, extendedUID, organizer, attendee)
	if err != nil {
		return err
	}
	extendedAccepted, err := strictITIPFreeBusyControl(ctx, t, state, "19e.17 free-busy extended control", extendedUID, organizer, attendee, extendedBody)
	if err != nil {
		return err
	}
	for _, mutation := range strictITIPMutations(table) {
		if mutation.Operation == "value" || mutation.Rule.Path != "PRODID" && mutation.Rule.Path != "VERSION" && mutation.Rule.Path != "CALSCALE" {
			continue
		}
		if mutation.Extended != 0 && !extendedAccepted {
			continue
		}
		body, err := strictITIPMutationBody(table, mutation, uid+"-"+strings.ReplaceAll(mutation.Name, " ", "-"), organizer, attendee)
		if err != nil {
			return err
		}
		if err := strictITIPFreeBusyRejection(ctx, t, state, "19e.17 free-busy common "+mutation.Name, body); err != nil {
			return err
		}
	}
	for _, method := range strictITIPMethods {
		if _, err := strictITIPTableFor("VFREEBUSY", method); err == nil {
			continue
		}
		cellUID := fmt.Sprintf("urn:caldavtest:itip:freebusy:VFREEBUSY:%s:%x", method, t.Fixtures.RNG().Uint64())
		body, err := strictITIPCellBody("VFREEBUSY", method, cellUID, organizer, attendee)
		if err != nil {
			return err
		}
		if err := strictITIPFreeBusyRejection(ctx, t, state, "19e.17 free-busy cell VFREEBUSY "+method, body); err != nil {
			return err
		}
	}
	return nil
}

func strictITIPRun(ctx context.Context, t *harness.T) error {
	endpoints, second, first, err := strictEntryPointDiscover(ctx, t)
	if err != nil {
		return err
	}
	state := &strictITIPRunState{endpoints: endpoints, firstTracker: newStrictEntryPointTracker(), secondTracker: newStrictEntryPointTracker()}
	endpoints.first.track = func(href string) {
		state.firstTracker.track(href)
		t.Fixtures.Track(href)
	}
	endpoints.second.track = state.secondTracker.track
	state.initial, err = strictEntryPointSnapshot(ctx, endpoints)
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := harness.CleanupContext(ctx, 45*time.Second)
		defer cancel()
		cleanup := func() {
			strictEntryPointCleanup(cleanupCtx, t, t.Client2, state.secondTracker, "19e.17 second user")
			strictEntryPointCleanup(cleanupCtx, t, t.Client, state.firstTracker, "19e.17 first user")
		}
		cleanup()
		residual, residualErr := strictEntryPointSnapshot(cleanupCtx, endpoints)
		if residualErr != nil {
			t.Errorf("19e.17 residual snapshot: %v", residualErr)
		} else {
			strictEntryPointDiff(cleanupCtx, t, endpoints, state.initial, residual)
		}
		cleanup()
		final, finalErr := strictEntryPointSnapshot(cleanupCtx, endpoints)
		if finalErr != nil {
			t.Errorf("19e.17 final snapshot: %v", finalErr)
		} else {
			strictEntryPointExpectUnchanged(t, "19e.17 cleanup", strictEntryPointDiff(cleanupCtx, t, endpoints, state.initial, final))
		}
	}()
	if err := strictITIPRunGeneral(ctx, t, state, first, second); err != nil {
		return err
	}
	if err := strictITIPRunFreeBusy(ctx, t, state, first, second); err != nil {
		return err
	}
	if err := strictITIPRunImplicit(ctx, t, state, second, first); err != nil {
		return err
	}
	t.Notef("19e.17 matrix general accepted/refused controls %d/%d, general rejections %d, free-busy rejections %d, implicit rejections %d", state.generalAccept, state.generalRefuse, state.generalProbes, state.freeBusyProbes, state.implicitProbes)
	if state.generalProbes == 0 && state.freeBusyProbes == 0 && state.implicitProbes == 0 {
		return fmt.Errorf("19e.17 no applicable negative profile could be verified: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func registerStrictITIPMatrix(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-itip-method-component-matrix",
		Cases: []harness.Case{{
			ID: strictITIPMatrixCaseID, Group: "strict-itip-method-component-matrix", Kind: harness.Negative,
			Requires: []string{"calendar-access"}, RequiresFunc: strictEntryPointRequired,
			Run: strictITIPRun,
		}},
	})
}
