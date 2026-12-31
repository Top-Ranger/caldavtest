package groups

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictEntryPointCaseID = "19d.12-scheduling-entry-point-state-matrix"

type strictEntryPointTracker struct {
	seen  map[string]bool
	paths []string
}

func newStrictEntryPointTracker() *strictEntryPointTracker {
	return &strictEntryPointTracker{seen: map[string]bool{}}
}

func (t *strictEntryPointTracker) track(href string) {
	canonical := strictDefaultCalendarHref(href)
	if canonical == "" || t.seen[canonical] {
		return
	}
	t.seen[canonical] = true
	t.paths = append(t.paths, canonical)
}

type strictEntryPointCreated struct {
	component     string
	probe         string
	uid           string
	sourcePath    string
	deliveredPath string
	stored        []byte
}

func strictEntryPointCreate(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, calendar, component, organizer, attendee, name string) (*strictEntryPointCreated, error) {
	label := "19d.12 " + component + " " + name + " create"
	uid := fmt.Sprintf("strict-entry-%s-%s-%x@caldavtest.local", strings.ToLower(component), name, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, name+"-"+strings.ToLower(component)+".ics")
	endpoints.second.track(path)
	body := strictSchedulingMatrixSourceBody(component, uid, organizer, attendee, "Entry point "+name)
	resp, after, diff, err := strictEntryPointCaptureAround(ctx, t, endpoints, func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client2, path, body)
	})
	if err != nil {
		return nil, err
	}
	valid := strictExpectStatus(t, label+" response", resp, 201)
	valid = strictEntryPointExpectMembership(t, label, diff) && valid
	sourceHref, ok := strictEntryPointEffectHref(t, label+" second-user calendar", diff.second.calendar, strictSchedulingMatrixAdded)
	valid = ok && sourceHref == strictDefaultCalendarHref(path) && valid
	deliveredHref, ok := strictEntryPointEffectHref(t, label+" first-user calendar", diff.first.calendar, strictSchedulingMatrixAdded)
	valid = ok && valid
	messageHref, ok := strictEntryPointAdditionHref(t, label+" first-user inbox", diff.first.inbox, 1)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" second-user inbox", diff.second.inbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" second-user outbox", diff.second.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" first-user outbox", diff.first.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	if messageHref != "" {
		method := strictSchedulingMatrixVerifyMessage(t, label+" message", after.first.inbox[messageHref], component, uid, organizer, attendee, []string{"REQUEST"}, "")
		valid = method == "REQUEST" && valid
	}
	if deliveredHref != "" {
		valid = strictSchedulingMatrixVerifyStored(t, label+" delivered object", after.first.calendars[deliveredHref], component, uid, organizer, attendee, 1) && valid
	}
	stored, err := strictSchedulingMatrixGet(ctx, t.Client2, path, 200)
	if err != nil {
		return nil, err
	}
	valid = strictSchedulingMatrixVerifyStored(t, label+" source", stored, component, uid, organizer, attendee, 1) && valid
	if !valid {
		return nil, fmt.Errorf("%s control failed", label)
	}
	return &strictEntryPointCreated{component: component, uid: uid, sourcePath: path, deliveredPath: deliveredHref, stored: stored}, nil
}

func strictEntryPointRejectPut(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, created *strictEntryPointCreated, path string, body []byte, overwrite bool) error {
	mode := "create"
	label := "19d.12 " + created.component + " " + created.probe + " stored METHOD " + mode
	if overwrite {
		mode = "overwrite"
		label = "19d.12 " + created.component + " " + created.probe + " stored METHOD " + mode
	}
	endpoints.second.track(path)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, endpoints, func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, t.Client2, path, body)
	})
	if err != nil {
		return err
	}
	strictEntryPointExpectUnchanged(t, label, diff)
	strictExpectErrorIn(t, label+" rejection", resp, caldavNamespace, "valid-calendar-object-resource", 403, 409)
	stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: strictDefaultCalendarRequestPath(path)})
	if err != nil {
		return err
	}
	if overwrite {
		if !strictExpectStatus(t, label+" source readback", stored, 200) {
			return nil
		}
		if !ical.EqualUnordered(created.stored, stored.Body) {
			t.Errorf("%s: rejected overwrite changed the stored source", label)
		}
	} else if !strictExpectStatus(t, label+" target readback", stored, 404) {
		return nil
	}
	return nil
}

func strictEntryPointOrganizerDelete(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, created *strictEntryPointCreated, organizer, attendee string) error {
	label := "19d.12 " + created.component + " organizer DELETE"
	resp, after, diff, err := strictEntryPointCaptureAround(ctx, t, endpoints, func() (*client.Response, error) {
		return strictSchedulingMatrixDelete(ctx, t.Client2, created.sourcePath)
	})
	if err != nil {
		return err
	}
	valid := strictExpectStatus(t, label+" response", resp, 200, 204)
	valid = strictEntryPointExpectMembership(t, label, diff) && valid
	href, ok := strictEntryPointEffectHref(t, label+" second-user calendar", diff.second.calendar, strictSchedulingMatrixRemoved)
	valid = ok && href == strictDefaultCalendarHref(created.sourcePath) && valid
	href, ok = strictEntryPointEffectHref(t, label+" first-user calendar", diff.first.calendar, strictSchedulingMatrixChanged)
	valid = ok && href == strictDefaultCalendarHref(created.deliveredPath) && valid
	messageHref, ok := strictEntryPointAdditionHref(t, label+" first-user inbox", diff.first.inbox, 1)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" second-user inbox", diff.second.inbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" first-user outbox", diff.first.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" second-user outbox", diff.second.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	if messageHref != "" {
		method := strictSchedulingMatrixVerifyMessage(t, label+" message", after.first.inbox[messageHref], created.component, created.uid, organizer, attendee, []string{"CANCEL"}, "")
		valid = method == "CANCEL" && valid
		valid = strictSchedulingMatrixExpectProperty(t, label+" message STATUS", after.first.inbox[messageHref], created.component, "STATUS", "CANCELLED") && valid
	}
	if _, err := strictSchedulingMatrixGet(ctx, t.Client2, created.sourcePath, 404); err != nil {
		return err
	}
	delivered, err := strictSchedulingMatrixGet(ctx, t.Client, created.deliveredPath, 200)
	if err != nil {
		return err
	}
	valid = strictSchedulingMatrixExpectProperty(t, label+" delivered STATUS", delivered, created.component, "STATUS", "CANCELLED") && valid
	if !valid {
		return fmt.Errorf("%s control failed", label)
	}
	return nil
}

func strictEntryPointAttendeeDelete(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, created *strictEntryPointCreated, organizer, attendee string) error {
	label := "19d.12 " + created.component + " attendee DELETE"
	resp, after, diff, err := strictEntryPointCaptureAround(ctx, t, endpoints, func() (*client.Response, error) {
		return strictSchedulingMatrixDelete(ctx, t.Client, created.deliveredPath)
	})
	if err != nil {
		return err
	}
	valid := strictExpectStatus(t, label+" response", resp, 200, 204)
	valid = strictEntryPointExpectMembership(t, label, diff) && valid
	href, ok := strictEntryPointEffectHref(t, label+" first-user calendar", diff.first.calendar, strictSchedulingMatrixRemoved)
	valid = ok && href == strictDefaultCalendarHref(created.deliveredPath) && valid
	href, ok = strictEntryPointEffectHref(t, label+" second-user calendar", diff.second.calendar, strictSchedulingMatrixChanged)
	valid = ok && href == strictDefaultCalendarHref(created.sourcePath) && valid
	messageHref, ok := strictEntryPointAdditionHref(t, label+" second-user inbox", diff.second.inbox, 1)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" first-user inbox", diff.first.inbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" first-user outbox", diff.first.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, label+" second-user outbox", diff.second.outbox, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	if messageHref != "" {
		method := strictSchedulingMatrixVerifyMessage(t, label+" message", after.second.inbox[messageHref], created.component, created.uid, organizer, attendee, []string{"REPLY"}, "DECLINED")
		valid = method == "REPLY" && valid
	}
	if href != "" {
		valid = strictSchedulingMatrixExpectParameter(t, label+" organizer PARTSTAT", after.second.calendars[href], created.component, "ATTENDEE", attendee, "PARTSTAT", "DECLINED") && valid
	}
	stored, err := strictSchedulingMatrixGet(ctx, t.Client2, created.sourcePath, 200)
	if err != nil {
		return err
	}
	valid = strictSchedulingMatrixExpectParameter(t, label+" source readback", stored, created.component, "ATTENDEE", attendee, "PARTSTAT", "DECLINED") && valid
	if _, err := strictSchedulingMatrixGet(ctx, t.Client, created.deliveredPath, 404); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("%s control failed", label)
	}
	return nil
}

func strictEntryPointRunComponent(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, calendar, component, organizer, attendee string) error {
	created, err := strictEntryPointCreate(ctx, t, endpoints, calendar, component, organizer, attendee, "organizer")
	if err != nil {
		return err
	}
	for _, method := range []string{"REQUEST", "REPLY", "ADD", "CANCEL"} {
		createBody, err := strictAllowedChangeEditProperty(strictSchedulingMatrixSourceBody(component, created.uid+"-"+strings.ToLower(method), organizer, attendee, "Invalid stored method"), strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
		if err != nil {
			return err
		}
		createPath := fixtures.JoinPath(calendar, "invalid-"+strings.ToLower(method)+"-"+strings.ToLower(component)+".ics")
		createProbe := &strictEntryPointCreated{component: component, probe: method, uid: created.uid, sourcePath: createPath, stored: createBody}
		if err := strictEntryPointRejectPut(ctx, t, endpoints, createProbe, createPath, createBody, false); err != nil {
			return err
		}
		overwriteBody, err := strictAllowedChangeEditProperty(created.stored, strictAllowedChangeTarget{component: "VCALENDAR"}, "METHOD", "add", method)
		if err != nil {
			return err
		}
		overwriteProbe := *created
		overwriteProbe.probe = method
		if err := strictEntryPointRejectPut(ctx, t, endpoints, &overwriteProbe, created.sourcePath, overwriteBody, true); err != nil {
			return err
		}
	}
	if err := strictEntryPointOrganizerDelete(ctx, t, endpoints, created, organizer, attendee); err != nil {
		return err
	}
	attendeeCreated, err := strictEntryPointCreate(ctx, t, endpoints, calendar, component, organizer, attendee, "attendee")
	if err != nil {
		return err
	}
	return strictEntryPointAttendeeDelete(ctx, t, endpoints, attendeeCreated, organizer, attendee)
}

func strictEntryPointAllowAdditions(t *harness.T, label string, changes strictForceSendChanges) bool {
	if len(changes.changed) == 0 && len(changes.removed) == 0 {
		return true
	}
	t.Errorf("%s: preexisting objects changed: added %q changed %q removed %q", label, changes.added, changes.changed, changes.removed)
	return false
}

func strictEntryPointFreeBusyControl(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, organizer, attendee string) (bool, error) {
	uid := fmt.Sprintf("strict-entry-freebusy-control-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	body := strictFreeBusyLexical(strictFreeBusyRequestBody(uid, organizer, attendee), 1)
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, endpoints, func() (*client.Response, error) {
		return t.Client.Do(ctx, client.Request{Method: "POST", Path: endpoints.first.outbox, Body: body, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
	})
	if err != nil {
		return false, err
	}
	if resp.Status == 403 || resp.Status == 404 || resp.Status == 405 || resp.Status == 501 {
		validOrganizer, xmlErr := strictHasXMLElement(resp.Body, caldavNamespace, "valid-organizer")
		if xmlErr == nil && validOrganizer {
			t.Errorf("19d.12 valid free-busy control organizer was rejected")
			return true, fmt.Errorf("valid free-busy control returned valid-organizer")
		}
		if strictEntryPointClean(diff) {
			return false, fmt.Errorf("free-busy POST returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		return true, fmt.Errorf("refused free-busy control changed state")
	}
	valid := strictExpectStatus(t, "19d.12 valid free-busy control", resp, 200)
	valid = strictEntryPointExpectMembership(t, "19d.12 valid free-busy control", diff) && valid
	_, ok := strictEntryPointEffectHref(t, "19d.12 valid free-busy control first-user calendar", diff.first.calendar, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	_, ok = strictEntryPointEffectHref(t, "19d.12 valid free-busy control second-user calendar", diff.second.calendar, strictSchedulingMatrixNoEffect)
	valid = ok && valid
	valid = strictEntryPointAllowAdditions(t, "19d.12 valid free-busy control first-user inbox", diff.first.inbox) && valid
	valid = strictEntryPointAllowAdditions(t, "19d.12 valid free-busy control second-user inbox", diff.second.inbox) && valid
	valid = strictEntryPointAllowAdditions(t, "19d.12 valid free-busy control first-user outbox", diff.first.outbox) && valid
	valid = strictEntryPointAllowAdditions(t, "19d.12 valid free-busy control second-user outbox", diff.second.outbox) && valid
	valid = strictFreeBusyVerifyControl(t, "19d.12 valid free-busy control", resp, uid, organizer, attendee) && valid
	if !valid {
		return true, fmt.Errorf("valid free-busy control failed")
	}
	return true, nil
}

func strictEntryPointExpectFreeBusyRejection(t *harness.T, label string, resp *client.Response, probe strictEntryPointFreeBusyProbe) {
	for _, alternative := range probe.alternatives {
		statusMatches := false
		for _, status := range alternative.statuses {
			statusMatches = statusMatches || resp.Status == status
		}
		if statusMatches && strictErrorPrecondition(resp.Body, caldavNamespace, alternative.precondition) {
			return
		}
	}
	strictExpectErrorIn(t, label, resp, caldavNamespace, probe.precondition, probe.statuses...)
}

func strictEntryPointRejectFreeBusy(ctx context.Context, t *harness.T, endpoints *strictEntryPointEndpoints, probe strictEntryPointFreeBusyProbe, body []byte) error {
	label := "19d.12 free-busy " + probe.name
	resp, _, diff, err := strictEntryPointCaptureAround(ctx, t, endpoints, func() (*client.Response, error) {
		return t.Client.Do(ctx, client.Request{Method: "POST", Path: endpoints.first.outbox, Body: body, Headers: map[string]string{"Content-Type": probe.contentType}})
	})
	if err != nil {
		return err
	}
	strictEntryPointExpectUnchanged(t, label, diff)
	strictEntryPointExpectFreeBusyRejection(t, label+" rejection", resp, probe)
	return nil
}

func strictEntryPointCleanup(ctx context.Context, t *harness.T, cl *client.Client, tracker *strictEntryPointTracker, label string) {
	for i := len(tracker.paths) - 1; i >= 0; i-- {
		if err := strictImplicitFailureDelete(ctx, cl, tracker.paths[i]); err != nil {
			t.Errorf("%s cleanup %s: %v", label, tracker.paths[i], err)
		}
	}
}

func strictEntryPointResetObjects(t *harness.T, firstTracker, secondTracker *strictEntryPointTracker, preserve map[string]bool, label string) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cleanup := func(cl *client.Client, tracker *strictEntryPointTracker, label string) {
		remaining := make([]string, 0, len(tracker.paths))
		for index := len(tracker.paths) - 1; index >= 0; index-- {
			path := tracker.paths[index]
			if preserve[path] {
				remaining = append(remaining, path)
				continue
			}
			if err := strictImplicitFailureDelete(ctx, cl, path); err != nil {
				t.Errorf("%s intermediate cleanup %s: %v", label, path, err)
				remaining = append(remaining, path)
				continue
			}
			if t.Fixtures != nil {
				t.Fixtures.Untrack(path)
			}
		}
		for left, right := 0, len(remaining)-1; left < right; left, right = left+1, right-1 {
			remaining[left], remaining[right] = remaining[right], remaining[left]
		}
		tracker.paths = remaining
		tracker.seen = make(map[string]bool, len(remaining))
		for _, path := range remaining {
			tracker.seen[path] = true
		}
	}
	cleanup(t.Client2, secondTracker, label+" second user")
	cleanup(t.Client, firstTracker, label+" first user")
}

func strictEntryPointRun(ctx context.Context, t *harness.T) error {
	endpoints, organizer, attendee, err := strictEntryPointDiscover(ctx, t)
	if err != nil {
		return err
	}
	firstTracker := newStrictEntryPointTracker()
	secondTracker := newStrictEntryPointTracker()
	endpoints.first.track = func(href string) {
		firstTracker.track(href)
		t.Fixtures.Track(href)
	}
	endpoints.second.track = secondTracker.track
	initial, err := strictEntryPointSnapshot(ctx, endpoints)
	if err != nil {
		return err
	}
	originalDefault := strictDefaultCalendarState{}
	restoreDefault := false
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if restoreDefault {
			inbox := strings.TrimPrefix(strictDefaultCalendarRequestPath(endpoints.first.inbox), "/")
			if err := strictRestoreDefaultCalendar(cleanupCtx, t, "19d.12 restore default calendar", inbox, originalDefault); err != nil {
				t.Errorf("19d.12 restore default calendar: %v", err)
			}
		}
		cleanup := func() {
			strictEntryPointCleanup(cleanupCtx, t, t.Client2, secondTracker, "19d.12 second user")
			strictEntryPointCleanup(cleanupCtx, t, t.Client, firstTracker, "19d.12 first user")
		}
		cleanup()
		residual, residualErr := strictEntryPointSnapshot(cleanupCtx, endpoints)
		if residualErr != nil {
			t.Errorf("19d.12 residual snapshot: %v", residualErr)
		} else {
			strictEntryPointDiff(cleanupCtx, t, endpoints, initial, residual)
		}
		cleanup()
		final, finalErr := strictEntryPointSnapshot(cleanupCtx, endpoints)
		if finalErr != nil {
			t.Errorf("19d.12 final snapshot: %v", finalErr)
		} else {
			strictEntryPointExpectUnchanged(t, "19d.12 cleanup", strictEntryPointDiff(cleanupCtx, t, endpoints, initial, final))
		}
	}()
	if initial.first.defaultCalendar == "" {
		inbox := strings.TrimPrefix(strictDefaultCalendarRequestPath(endpoints.first.inbox), "/")
		originalDefault, err = strictReadDefaultCalendar(ctx, t, "19d.12 original default calendar", inbox)
		if err != nil {
			return err
		}
		firstCalendar, err := strictCreateDefaultCalendarFixture(ctx, t, "strict-entry-points-attendee", "VEVENT", "VTODO")
		if err != nil {
			return err
		}
		firstTracker.track(firstCalendar)
		resp, err := strictWriteDefaultCalendar(ctx, t, inbox, strictDefaultCalendarState{Present: true, Href: "/" + firstCalendar})
		if err != nil {
			return err
		}
		outcome := strictDefaultCalendarPatch(t, "19d.12 establish attendee default calendar", inbox, resp, strictDefaultCalendarValidURL, strictDefaultCalendarNeeded, strictDefaultCalendarProtected)
		if !outcome.Success {
			return fmt.Errorf("attendee default calendar fixture was rejected: %w", fixtures.ErrUnsupported)
		}
		restoreDefault = true
	}
	calendar := fixtures.JoinPath(strictDefaultCalendarRequestPath(endpoints.second.homes[0]), t.Fixtures.Path("strict-entry-points"))
	secondTracker.track(calendar)
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "MKCALENDAR", Path: calendar,
		Body: dav.MkcalendarBody("strict-entry-points", "VEVENT", "VTODO"),
	})
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 || resp.Status == 501 {
		after, snapshotErr := strictEntryPointSnapshot(ctx, endpoints)
		if snapshotErr != nil {
			t.Errorf("19d.12 refused setup state could not be verified: %v", snapshotErr)
			return fmt.Errorf("refused entry-point MKCALENDAR state is inconclusive")
		}
		if strictEntryPointClean(strictEntryPointDiff(ctx, t, endpoints, initial, after)) {
			return fmt.Errorf("entry-point calendar returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		t.Errorf("19d.12 refused entry-point MKCALENDAR changed state")
		return fmt.Errorf("refused entry-point MKCALENDAR changed state")
	}
	if resp.Status != 201 {
		return fmt.Errorf("entry-point MKCALENDAR returned HTTP %d", resp.Status)
	}
	components, present, err := strictSchedulingMatrixCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	ranImplicit := false
	for _, component := range []string{"VEVENT", "VTODO"} {
		if present && !components[component] {
			t.Notef("19d.12 %s variants skipped: component is not advertised", component)
			continue
		}
		ranImplicit = true
		if err := strictEntryPointRunComponent(ctx, t, endpoints, calendar, component, organizer, attendee); err != nil {
			return err
		}
	}
	ranFreeBusy, freeBusyErr := strictEntryPointFreeBusyControl(ctx, t, endpoints, attendee, organizer)
	if freeBusyErr != nil {
		if errors.Is(freeBusyErr, fixtures.ErrUnsupported) && ranImplicit {
			t.Notef("19d.12 free-busy POST variants skipped: %v", freeBusyErr)
			return nil
		}
		return freeBusyErr
	}
	if !ranFreeBusy {
		return fmt.Errorf("free-busy control did not run")
	}
	for i, probe := range strictEntryPointFreeBusyProbes(attendee, organizer) {
		body, err := probe.body(fmt.Sprintf("strict-entry-freebusy-%02d-%x@caldavtest.local", i, t.Fixtures.RNG().Uint64()))
		if err != nil {
			return fmt.Errorf("%s fixture: %w", probe.name, err)
		}
		if probe.contentType == "" {
			probe.contentType = "text/calendar; charset=utf-8"
		}
		body = strictFreeBusyLexical(body, i%2)
		if err := strictEntryPointRejectFreeBusy(ctx, t, endpoints, probe, body); err != nil {
			return err
		}
	}
	if !ranImplicit {
		t.Notef("19d.12 implicit PUT/DELETE variants skipped: neither VEVENT nor VTODO is advertised")
	}
	return nil
}
