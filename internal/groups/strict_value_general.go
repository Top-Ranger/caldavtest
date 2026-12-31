package groups

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictValueRunState struct {
	endpoints           *strictEntryPointEndpoints
	firstTracker        *strictEntryPointTracker
	secondTracker       *strictEntryPointTracker
	initial             strictEntryPointState
	firstAddresses      []string
	secondAddresses     []string
	secondOutboxPresent bool
	firstCalendar       string
	secondCalendar      string
	controls            int
	refusals            int
	skipped             int
	probes              int
	topLevelFailures    int
	recipientFailures   int
	stale               int
	adaptiveAccepted    int
	adaptiveRejected    int
	serial              int
}

func strictValuePost(ctx context.Context, t *harness.T, state *strictValueRunState, message strictValueMessage, body []byte) (*client.Response, error) {
	endpoint := state.endpoints.first
	if message.secondOutbox {
		endpoint = state.endpoints.second
	}
	return endpoint.client.Do(ctx, client.Request{Method: "POST", Path: endpoint.outbox, Body: body, NoRedirect: true, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
}

func strictValueSend(ctx context.Context, t *harness.T, state *strictValueRunState, message strictValueMessage, body []byte) (*client.Response, error) {
	if message.putPath == "" {
		return strictValuePost(ctx, t, state, message, body)
	}
	endpoint := state.endpoints.first
	if message.secondUser {
		endpoint = state.endpoints.second
	}
	return endpoint.client.Do(ctx, client.Request{
		Method: "PUT", Path: strictDefaultCalendarRequestPath(message.putPath), Body: body,
		Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8", "If-None-Match": "*"},
	})
}

func strictValueDiscoverSecondOutbox(ctx context.Context, t *harness.T) ([]string, string, error) {
	resp, root, err := strictEntryPointPropfind(ctx, t.Client2, "/", "0", "<D:current-user-principal/>")
	if err != nil {
		return nil, "", err
	}
	response, err := strictEntryPointSingleResponse(root, "/")
	if err != nil {
		return nil, "", err
	}
	principal, err := strictEntryPointPropertyHref(t.Client2, resp, response, davNamespace, "current-user-principal", true)
	if err != nil {
		return nil, "", err
	}
	resp, root, err = strictEntryPointPropfind(ctx, t.Client2, principal, "0", `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`, `<C:schedule-outbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, "", err
	}
	response, err = strictEntryPointSingleResponse(root, principal)
	if err != nil {
		return nil, "", err
	}
	property := strictXMLProperty(response, caldavNamespace, "calendar-user-address-set", 200)
	if property == nil {
		return nil, "", fmt.Errorf("second-user principal missing calendar-user-address-set: %w", fixtures.ErrUnsupported)
	}
	var addresses []string
	for _, href := range strictXMLChildren(property, davNamespace, "href") {
		address := strings.TrimSpace(strictXMLText(href))
		if strictValueValidCalAddress("ATTENDEE:" + address) {
			addresses = append(addresses, address)
		}
	}
	if len(addresses) == 0 {
		return nil, "", fmt.Errorf("second-user calendar address is required: %w", fixtures.ErrUnsupported)
	}
	outboxProperty := strictXMLProperty(response, caldavNamespace, "schedule-outbox-URL", 200)
	if outboxProperty == nil {
		return addresses, "", nil
	}
	hrefs := strictXMLChildren(outboxProperty, davNamespace, "href")
	if len(hrefs) == 0 {
		return addresses, "", nil
	}
	outbox, err := strictEntryPointResponseHref(t.Client2, resp, hrefs[0])
	return addresses, outbox, err
}

func strictValueAlternateAddress(addresses []string, primary string) string {
	for _, address := range addresses {
		if address != primary {
			return address
		}
	}
	return ""
}

func strictValueRolesFor(state *strictValueRunState, table strictITIPTable, _ string) strictValueRoles {
	first := ""
	if len(state.firstAddresses) != 0 {
		first = state.firstAddresses[0]
	}
	second := ""
	if len(state.secondAddresses) != 0 {
		second = state.secondAddresses[0]
	}
	roles := strictValueRoles{
		organizer: first, alternateOrganizer: strictValueAlternateAddress(state.firstAddresses, first),
		attendee: second, delegate: strictValueAlternateAddress(state.secondAddresses, second),
		otherOrganizer: second, owner: first, secondOutbox: strictValueMethodSecondOutbox(table.Method),
		secondOutboxPresent: state.secondOutboxPresent,
	}
	return roles
}

func strictValueBodyHasUID(body []byte, uid string) bool {
	for _, property := range strictICalProperties(body, "UID") {
		if property.Value == uid {
			return true
		}
	}
	return false
}

func strictValueDiffInboxAdditions(t *harness.T, label string, after strictEntryPointState, diff strictEntryPointStateDiff, uid string) bool {
	valid := true
	for _, check := range []struct {
		label    string
		endpoint strictEntryPointEndpointSnapshot
		diff     strictEntryPointEndpointDiff
	}{{"first user", after.first, diff.first}, {"second user", after.second, diff.second}} {
		for _, objects := range []struct {
			name    string
			body    map[string][]byte
			changes strictForceSendChanges
			inbox   bool
		}{
			{name: "calendar", body: check.endpoint.calendars, changes: check.diff.calendar},
			{name: "inbox", body: check.endpoint.inbox, changes: check.diff.inbox, inbox: true},
			{name: "outbox", body: check.endpoint.outbox, changes: check.diff.outbox},
		} {
			if len(objects.changes.changed) != 0 || len(objects.changes.removed) != 0 || !objects.inbox && len(objects.changes.added) != 0 {
				t.Errorf("%s %s %s changed protected state: added=%q changed=%q removed=%q", label, check.label, objects.name, objects.changes.added, objects.changes.changed, objects.changes.removed)
				valid = false
			}
			for _, href := range objects.changes.added {
				if !objects.inbox || !strictValueBodyHasUID(objects.body[href], uid) {
					t.Errorf("%s %s %s addition %s is not owned by fixture UID %s", label, check.label, objects.name, href, uid)
					valid = false
				}
			}
		}
		if check.diff.membersChanged || check.diff.defaultChanged {
			t.Errorf("%s %s changed collection or default-calendar state", label, check.label)
			valid = false
		}
	}
	return valid
}

func strictValueDiffControlChanges(t *harness.T, label string, before, after strictEntryPointState, diff strictEntryPointStateDiff, uid string) bool {
	valid := true
	for _, check := range []struct {
		label  string
		before strictEntryPointEndpointSnapshot
		after  strictEntryPointEndpointSnapshot
		diff   strictEntryPointEndpointDiff
	}{{"first user", before.first, after.first, diff.first}, {"second user", before.second, after.second, diff.second}} {
		for _, href := range check.diff.calendar.added {
			if !strictValueBodyHasUID(check.after.calendars[href], uid) {
				t.Errorf("%s %s calendar addition %s is not owned by fixture UID %s", label, check.label, href, uid)
				valid = false
			}
		}
		for _, href := range check.diff.calendar.changed {
			if !strictValueBodyHasUID(check.before.calendars[href], uid) || !strictValueBodyHasUID(check.after.calendars[href], uid) {
				t.Errorf("%s %s calendar change %s is not owned by fixture UID %s", label, check.label, href, uid)
				valid = false
			}
		}
		if len(check.diff.calendar.removed) != 0 {
			t.Errorf("%s %s calendar removed preexisting objects: %q", label, check.label, check.diff.calendar.removed)
			valid = false
		}
		for _, href := range check.diff.inbox.added {
			if !strictValueBodyHasUID(check.after.inbox[href], uid) {
				t.Errorf("%s %s inbox addition %s is not owned by fixture UID %s", label, check.label, href, uid)
				valid = false
			}
		}
		if len(check.diff.inbox.changed) != 0 || len(check.diff.inbox.removed) != 0 {
			t.Errorf("%s %s inbox changed preexisting messages: changed=%q removed=%q", label, check.label, check.diff.inbox.changed, check.diff.inbox.removed)
			valid = false
		}
		if len(check.diff.outbox.added) != 0 || len(check.diff.outbox.changed) != 0 || len(check.diff.outbox.removed) != 0 {
			t.Errorf("%s %s outbox changed: added=%q changed=%q removed=%q", label, check.label, check.diff.outbox.added, check.diff.outbox.changed, check.diff.outbox.removed)
			valid = false
		}
		if check.diff.membersChanged || check.diff.defaultChanged {
			t.Errorf("%s %s changed collection or default-calendar state", label, check.label)
			valid = false
		}
	}
	return valid
}

func strictValueControl(ctx context.Context, t *harness.T, state *strictValueRunState, label string, message strictValueMessage, uid, organizer, attendee string) (bool, error) {
	before, err := strictEntryPointSnapshot(ctx, state.endpoints)
	if err != nil {
		return false, err
	}
	resp, err := strictValueSend(ctx, t, state, message, strictITIPSerialize(message.root))
	if err != nil {
		return false, err
	}
	after, err := strictEntryPointSnapshot(ctx, state.endpoints)
	if err != nil {
		return false, err
	}
	diff := strictEntryPointDiff(ctx, t, state.endpoints, before, after)
	strictNoteStatus(t, label, resp)
	if message.putPath != "" && resp.Status == 412 {
		return false, fmt.Errorf("%s original seed path %s already exists", label, message.putPath)
	}
	if message.putPath != "" && resp.Status >= 200 && resp.Status < 300 && resp.Status != 201 {
		return false, fmt.Errorf("%s original seed returned HTTP %d, want 201 create", label, resp.Status)
	}
	if resp.Status >= 200 && resp.Status < 300 {
		if !strictValueDiffControlChanges(t, label, before, after, diff, uid) {
			return false, fmt.Errorf("%s changed preexisting or unowned state", label)
		}
		if message.freeBusyControl && !strictFreeBusyVerifyControl(t, label, resp, uid, organizer, attendee) {
			return false, fmt.Errorf("%s returned an invalid free-busy schedule response", label)
		}
		state.controls++
		return true, nil
	}
	if !strictEntryPointClean(diff) {
		strictEntryPointExpectUnchanged(t, label+" refused control", diff)
		return false, fmt.Errorf("%s refusal changed state", label)
	}
	state.refusals++
	t.Notef("%s: profile skipped after unchanged HTTP %d refusal", label, resp.Status)
	return false, nil
}

func strictValueSeedOriginal(ctx context.Context, t *harness.T, state *strictValueRunState, chain *strictValueChain) (bool, error) {
	method := chain.profile.table.Method
	switch method {
	case "ADD", "REPLY", "REFRESH", "COUNTER", "DECLINECOUNTER":
	default:
		return true, nil
	}
	if chain.profile.table.Component == "VFREEBUSY" || len(chain.setup) == 0 || chain.original == nil {
		return true, nil
	}
	secondUser := !strictValueMethodSecondOutbox(method)
	calendar := state.firstCalendar
	if secondUser {
		calendar = state.secondCalendar
	}
	if calendar == "" {
		return false, fmt.Errorf("19e.18 %s original seed has no default calendar: %w", chain.profile.name, fixtures.ErrUnsupported)
	}
	originalTable := chain.setup[0].table
	root := strictITIPClone(chain.original)
	if err := strictITIPRemove(root, strictITIPRule{Path: "METHOD", Kind: "P"}); err != nil {
		return false, err
	}
	components := strictValueMainComponents(root, originalTable.Component)
	if len(components) == 0 {
		return false, fmt.Errorf("19e.18 %s original seed has no component", chain.profile.name)
	}
	for _, component := range components {
		for index, line := range component.Properties {
			if strictITIPPropertyName(line) == "ATTENDEE" {
				component.Properties[index] = strictValueSetParameter(line, "SCHEDULE-AGENT", "CLIENT")
			}
		}
	}
	uid := strictITIPPropertyValue(strictValuePropertyLine(components[0], "UID"))
	digest := sha256.Sum256([]byte(uid))
	message := strictValueMessage{table: originalTable, root: root, secondUser: secondUser, putPath: fixtures.JoinPath(calendar, t.Fixtures.Path(fmt.Sprintf("value-%x.ics", digest[:8])))}
	return strictValueControl(ctx, t, state, "19e.18 "+chain.profile.name+" original seed", message, uid, chain.roles.organizer, chain.roles.attendee)
}

func strictValueRunMessages(ctx context.Context, t *harness.T, state *strictValueRunState, chain *strictValueChain, includeCandidate bool) (bool, error) {
	accepted, err := strictValueSeedOriginal(ctx, t, state, chain)
	if err != nil || !accepted {
		return accepted, err
	}
	messages := append([]strictValueMessage{}, chain.setup...)
	if includeCandidate {
		messages = append(messages, chain.candidate)
	}
	for index, message := range messages {
		components := strictValueMainComponents(message.root, message.table.Component)
		if len(components) == 0 {
			return false, fmt.Errorf("%s control %d has no component", chain.profile.name, index)
		}
		uid := strictITIPPropertyValue(strictValuePropertyLine(components[0], "UID"))
		accepted, err := strictValueControl(ctx, t, state, fmt.Sprintf("19e.18 %s control %d", chain.profile.name, index), message, uid, chain.roles.organizer, chain.roles.attendee)
		if err != nil || !accepted {
			return accepted, err
		}
	}
	return true, nil
}

func strictValueGeneralFailureResponse(resp *client.Response) (bool, error) {
	if resp.Status >= 400 && resp.Status <= 599 {
		return true, nil
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return false, nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return false, nil
	}
	if root == nil || root.Name.Space != caldavNamespace || root.Name.Local != "schedule-response" {
		return false, nil
	}
	responses := strictXMLChildren(root, caldavNamespace, "response")
	if len(responses) == 0 {
		return false, nil
	}
	for _, response := range responses {
		recipients := strictXMLChildren(response, caldavNamespace, "recipient")
		if len(recipients) != 1 {
			return false, nil
		}
		hrefs := strictXMLChildren(recipients[0], davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return false, nil
		}
		statuses := strictXMLChildren(response, caldavNamespace, "request-status")
		if len(statuses) == 0 {
			return false, nil
		}
		for _, status := range statuses {
			class, ok := strictITIPStatusClass(strings.TrimSpace(strictXMLText(status)))
			if !ok || class != '4' && class != '5' {
				return false, nil
			}
		}
	}
	return true, nil
}

func strictValueNegative(ctx context.Context, t *harness.T, state *strictValueRunState, label string, message strictValueMessage, body []byte, outcome strictValueOutcome, uid, organizer, attendee string) error {
	resp, after, diff, err := strictEntryPointCaptureAround(ctx, t, state.endpoints, func() (*client.Response, error) {
		return strictValuePost(ctx, t, state, message, body)
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, resp)
	state.probes++
	valid := true
	switch outcome {
	case strictValueGeneral:
		failure, responseErr := strictValueGeneralFailureResponse(resp)
		if responseErr != nil {
			return fmt.Errorf("%s: %w", label, responseErr)
		}
		if !failure {
			t.Errorf("%s: HTTP %d is neither a top-level failure nor an all-failed recipient schedule-response", label, resp.Status)
			valid = false
		} else if resp.Status >= 400 {
			state.topLevelFailures++
		} else {
			state.recipientFailures++
		}
		valid = strictEntryPointExpectUnchanged(t, label, diff) && valid
	case strictValueOrganizer:
		valid = strictExpectError(t, label, resp, 403, caldavNamespace, "valid-organizer")
		valid = strictEntryPointExpectUnchanged(t, label, diff) && valid
	case strictValueFreeBusy:
		valid = strictExpectError(t, label, resp, 400, caldavNamespace, "valid-scheduling-message")
		valid = strictEntryPointExpectUnchanged(t, label, diff) && valid
	case strictValueStale:
		if resp.Status < 200 || resp.Status >= 300 {
			t.Errorf("%s: stale revision returned HTTP %d, want 2xx with no calendar change", label, resp.Status)
			valid = false
		}
		valid = strictValueDiffInboxAdditions(t, label, after, diff, uid) && valid
		state.stale++
	case strictValueAdaptive:
		if resp.Status == 400 {
			valid = strictExpectError(t, label, resp, 400, caldavNamespace, "valid-scheduling-message")
			valid = strictEntryPointExpectUnchanged(t, label, diff) && valid
			state.adaptiveRejected++
		} else if resp.Status == 200 {
			valid = strictValueDiffInboxAdditions(t, label, after, diff, uid) && valid
			valid = strictFreeBusyVerifyControl(t, label, resp, uid, organizer, attendee) && valid
			state.adaptiveAccepted++
		} else {
			t.Errorf("%s: adaptive parameter returned HTTP %d, want validated 200 or exact 400", label, resp.Status)
			valid = false
		}
	default:
		return fmt.Errorf("%s has unknown outcome %s", label, outcome)
	}
	if !valid {
		return fmt.Errorf("%s response or state verification failed", label)
	}
	return nil
}

func strictValueRunProfile(ctx context.Context, t *harness.T, state *strictValueRunState, profile strictValueProfile) error {
	roles := strictValueRolesFor(state, profile.table, profile.kind)
	if profile.kind == "publish" {
		state.skipped++
		t.Notef("19e.18 %s: recipient-dependent PUBLISH profile skipped because the message has no recipients", profile.name)
		return nil
	}
	if roles.secondOutbox && !roles.secondOutboxPresent {
		state.skipped++
		t.Notef("19e.18 %s: second outbox unavailable; profile skipped", profile.name)
		return nil
	}
	if profile.kind == "delegation" && roles.delegate == "" {
		state.skipped++
		t.Notef("19e.18 %s: no delegate address; profile skipped", profile.name)
		return nil
	}
	if state.serial > 0 {
		strictEntryPointResetObjects(t, state.firstTracker, state.secondTracker, nil, "19e.18")
	}
	state.serial++
	baseUID := fmt.Sprintf("urn:caldavtest:value:%s:%d:%x", profile.name, state.serial, t.Fixtures.RNG().Uint64())
	control, err := strictValueBuildChain(profile, baseUID+"-control", roles)
	if err != nil {
		return err
	}
	negative, err := strictValueBuildChain(profile, baseUID+"-negative", roles)
	if err != nil {
		return err
	}
	if err := strictValueValidateChain(control, roles); err != nil {
		return err
	}
	if err := strictValueValidateChain(negative, roles); err != nil {
		return err
	}
	accepted, err := strictValueRunMessages(ctx, t, state, control, true)
	if err != nil || !accepted {
		if !accepted && err == nil {
			state.skipped++
		}
		return err
	}
	accepted, err = strictValueRunMessages(ctx, t, state, negative, false)
	if err != nil || !accepted {
		if !accepted && err == nil {
			state.skipped++
		}
		return err
	}
	for _, mutation := range profile.mutations {
		if mutation.name == "wrong-outbox-organizer" && roles.otherOrganizer == "" {
			state.skipped++
			t.Notef("19e.18 %s %s: no distinct non-owner address; probe skipped", profile.name, mutation.name)
			continue
		}
		fixture, err := strictValueMutationFixture(negative, mutation)
		if err != nil {
			return fmt.Errorf("%s %s: %w", profile.name, mutation.name, err)
		}
		if err := strictValueExpectedViolation(fixture, mutation.expected); err != nil {
			return fmt.Errorf("%s %s: %w", profile.name, mutation.name, err)
		}
		components := strictValueMainComponents(fixture.root, fixture.table.Component)
		if len(components) == 0 {
			return fmt.Errorf("%s %s has no component", profile.name, mutation.name)
		}
		uid := strictITIPPropertyValue(strictValuePropertyLine(components[0], "UID"))
		label := "19e.18 " + profile.name + " " + mutation.name
		if err := strictValueNegative(ctx, t, state, label, negative.candidate, strictITIPSerialize(fixture.root), mutation.outcome, uid, roles.organizer, roles.attendee); err != nil {
			return err
		}
	}
	return nil
}

func strictValueRunFreeBusyParameters(ctx context.Context, t *harness.T, state *strictValueRunState, profiles []strictValueProfile) error {
	for _, profile := range profiles {
		if profile.kind != "freebusy-parameters" {
			continue
		}
		roles := strictValueRolesFor(state, profile.table, profile.kind)
		if state.serial > 0 {
			strictEntryPointResetObjects(t, state.firstTracker, state.secondTracker, nil, "19e.18")
		}
		state.serial++
		baseUID := fmt.Sprintf("urn:caldavtest:value:%s:%d:%x", profile.name, state.serial, t.Fixtures.RNG().Uint64())
		control, _, err := strictValueFreeBusyRoot(baseUID+"-control", roles)
		if err != nil {
			return err
		}
		message := strictValueMessage{table: profile.table, root: control, freeBusyControl: true}
		uid := strictITIPPropertyValue(strictValuePropertyLine(strictValueMainComponents(control, "VFREEBUSY")[0], "UID"))
		accepted, err := strictValueControl(ctx, t, state, "19e.18 "+profile.name+" control", message, uid, roles.organizer, roles.attendee)
		if err != nil || !accepted {
			if !accepted && err == nil {
				state.skipped++
			}
			return err
		}
		for _, probe := range strictValueFreeBusyProbes() {
			root, _, err := strictValueFreeBusyProbeRoot(baseUID+"-"+probe.name, roles, probe)
			if err != nil {
				return err
			}
			if err := strictValueValidateFreeBusyProbe(root, probe); err != nil {
				return fmt.Errorf("%s %s: %w", profile.name, probe.name, err)
			}
			uid := strictITIPPropertyValue(strictValuePropertyLine(strictValueMainComponents(root, "VFREEBUSY")[0], "UID"))
			message := strictValueMessage{table: profile.table, root: root}
			if err := strictValueNegative(ctx, t, state, "19e.18 "+profile.name+" "+probe.name, message, strictITIPSerialize(root), probe.outcome, uid, roles.organizer, roles.attendee); err != nil {
				return err
			}
		}
	}
	return nil
}

func strictValueRun(ctx context.Context, t *harness.T) error {
	profiles, err := strictValueProfiles()
	if err != nil {
		return err
	}
	return strictValueRunProfiles(ctx, t, profiles)
}

func strictValueRunProfiles(ctx context.Context, t *harness.T, profiles []strictValueProfile) error {
	endpoints, second, first, err := strictEntryPointDiscover(ctx, t)
	if err != nil {
		return err
	}
	secondAddresses, secondOutbox, err := strictValueDiscoverSecondOutbox(ctx, t)
	if err != nil && !errors.Is(err, fixtures.ErrUnsupported) {
		return err
	}
	if err != nil {
		t.Notef("19e.18 second outbox unavailable: %v", err)
	}
	if secondOutbox != "" {
		endpoints.second.outbox = secondOutbox
	}
	if len(secondAddresses) == 0 {
		secondAddresses = []string{second}
	}
	state := &strictValueRunState{
		endpoints: endpoints, firstTracker: newStrictEntryPointTracker(), secondTracker: newStrictEntryPointTracker(),
		firstAddresses: append([]string{}, t.Feats.CalendarUserAddresses...), secondAddresses: secondAddresses,
		secondOutboxPresent: secondOutbox != "",
	}
	if len(state.firstAddresses) == 0 {
		state.firstAddresses = []string{first}
	}
	endpoints.first.track = func(href string) {
		state.firstTracker.track(href)
		t.Fixtures.Track(href)
	}
	endpoints.second.track = state.secondTracker.track
	state.initial, err = strictEntryPointSnapshot(ctx, endpoints)
	if err != nil {
		return err
	}
	state.firstCalendar = state.initial.first.defaultCalendar
	state.secondCalendar = state.initial.second.defaultCalendar
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		cleanup := func() {
			strictEntryPointCleanup(cleanupCtx, t, t.Client2, state.secondTracker, "19e.18 second user")
			strictEntryPointCleanup(cleanupCtx, t, t.Client, state.firstTracker, "19e.18 first user")
		}
		cleanup()
		residual, residualErr := strictEntryPointSnapshot(cleanupCtx, endpoints)
		if residualErr != nil {
			t.Errorf("19e.18 residual snapshot: %v", residualErr)
		} else {
			strictEntryPointDiff(cleanupCtx, t, endpoints, state.initial, residual)
		}
		cleanup()
		final, finalErr := strictEntryPointSnapshot(cleanupCtx, endpoints)
		if finalErr != nil {
			t.Errorf("19e.18 final snapshot: %v", finalErr)
		} else {
			strictEntryPointExpectUnchanged(t, "19e.18 cleanup", strictEntryPointDiff(cleanupCtx, t, endpoints, state.initial, final))
		}
	}()
	for _, profile := range profiles {
		if profile.kind == "freebusy-parameters" {
			continue
		}
		if err := strictValueRunProfile(ctx, t, state, profile); err != nil {
			return err
		}
	}
	if err := strictValueRunFreeBusyParameters(ctx, t, state, profiles); err != nil {
		return err
	}
	t.Notef("19e.18 matrix controls %d, unchanged refusals %d, skipped %d, probes %d, top-level/recipient failures %d/%d, stale %d, adaptive accepted/rejected %d/%d", state.controls, state.refusals, state.skipped, state.probes, state.topLevelFailures, state.recipientFailures, state.stale, state.adaptiveAccepted, state.adaptiveRejected)
	if state.probes == 0 {
		return fmt.Errorf("19e.18 no applicable negative profile could be verified: %w", fixtures.ErrUnsupported)
	}
	return nil
}

func registerStrictValue(r *harness.Runner) {
	r.Register(harness.Group{Name: "strict-itip-value-consistency-matrix", Cases: []harness.Case{{
		ID: strictValueCaseID, Group: "strict-itip-value-consistency-matrix", Kind: harness.Negative,
		Requires: []string{"calendar-access"}, RequiresFunc: strictEntryPointRequired, Run: strictValueRun,
	}}})
}
