package groups

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictSchedulingDenialFixture struct {
	component     string
	uid           string
	organizer     string
	attendee      string
	sourcePath    string
	deliveredPath string
	sourceBody    []byte
	deliveredBody []byte
	operationBody []byte
}

type strictSchedulingDenialMatrixState struct {
	first              *strictSchedulingDenialEndpoint
	second             *strictSchedulingDenialEndpoint
	endpoints          *strictEntryPointEndpoints
	firstTracker       *strictEntryPointTracker
	secondTracker      *strictEntryPointTracker
	firstCalendar      string
	secondCalendar     string
	initial            strictEntryPointState
	components         map[string]map[string]bool
	componentsPresent  map[string]bool
	defaultOriginal    map[string]strictDefaultCalendarState
	defaultActive      map[string]bool
	calendarACL        *strictSchedulingDenialACL
	calendarACLChecked bool
	calendarACLErr     error
	deliveryACL        *strictSchedulingDenialACL
	deliveryACLChecked bool
	deliveryACLErr     error
	busy               map[string]*strictSchedulingDenialFixture
}

func strictSchedulingDenialNewMatrixState(first, second *strictSchedulingDenialEndpoint) *strictSchedulingDenialMatrixState {
	state := &strictSchedulingDenialMatrixState{
		first: first, second: second,
		firstTracker: newStrictEntryPointTracker(), secondTracker: newStrictEntryPointTracker(),
		components: map[string]map[string]bool{}, componentsPresent: map[string]bool{},
		defaultOriginal: map[string]strictDefaultCalendarState{}, defaultActive: map[string]bool{},
		busy: map[string]*strictSchedulingDenialFixture{},
	}
	state.endpoints = &strictEntryPointEndpoints{
		first:  &strictEntryPointEndpoint{client: first.client, homes: []string{first.home}, inbox: first.inbox, outbox: first.outbox, track: state.firstTracker.track},
		second: &strictEntryPointEndpoint{client: second.client, homes: []string{second.home}, inbox: second.inbox, outbox: second.outbox, track: state.secondTracker.track},
	}
	return state
}

func strictSchedulingDenialEndpointState(state *strictSchedulingDenialMatrixState, first bool) (*strictSchedulingDenialEndpoint, *strictEntryPointEndpoint, string) {
	if first {
		return state.first, state.endpoints.first, state.firstCalendar
	}
	return state.second, state.endpoints.second, state.secondCalendar
}

func strictSchedulingDenialTargetedEndpointSnapshot(ctx context.Context, endpoint *strictEntryPointEndpoint, calendar string) (strictEntryPointEndpointSnapshot, error) {
	state := strictEntryPointEndpointSnapshot{
		calendars: map[string][]byte{}, inbox: map[string][]byte{}, outbox: map[string][]byte{},
		calendarMembers: map[string]string{}, inboxMembers: map[string]string{}, outboxMembers: map[string]string{},
	}
	kind, members, objects, err := strictEntryPointReadCollection(ctx, endpoint.client, calendar, true)
	if err != nil {
		return state, err
	}
	if kind != "calendar" {
		return state, fmt.Errorf("fixture calendar %s has type %s", calendar, kind)
	}
	strictEntryPointMergeMembers(state.calendarMembers, members)
	for href, body := range objects {
		state.calendars[href] = body
	}
	_, members, objects, err = strictEntryPointReadCollection(ctx, endpoint.client, endpoint.inbox, true)
	if err != nil {
		return state, err
	}
	strictEntryPointMergeMembers(state.inboxMembers, members)
	for href, body := range objects {
		state.inbox[href] = body
	}
	if endpoint.outbox != "" {
		_, members, objects, err = strictEntryPointReadCollection(ctx, endpoint.client, endpoint.outbox, true)
		if err != nil {
			return state, err
		}
		strictEntryPointMergeMembers(state.outboxMembers, members)
		for href, body := range objects {
			state.outbox[href] = body
		}
	}
	return state, nil
}

func strictSchedulingDenialTargetedSnapshot(ctx context.Context, state *strictSchedulingDenialMatrixState) (strictEntryPointState, error) {
	first, err := strictSchedulingDenialTargetedEndpointSnapshot(ctx, state.endpoints.first, state.firstCalendar)
	if err != nil {
		return strictEntryPointState{}, err
	}
	second, err := strictSchedulingDenialTargetedEndpointSnapshot(ctx, state.endpoints.second, state.secondCalendar)
	if err != nil {
		return strictEntryPointState{}, err
	}
	return strictEntryPointState{first: first, second: second}, nil
}

func strictSchedulingDenialCapture(ctx context.Context, state *strictSchedulingDenialMatrixState, t *harness.T, operation func() (*client.Response, error)) (*client.Response, strictEntryPointState, strictEntryPointState, strictEntryPointStateDiff, error) {
	before, err := strictSchedulingDenialTargetedSnapshot(ctx, state)
	if err != nil {
		return nil, strictEntryPointState{}, strictEntryPointState{}, strictEntryPointStateDiff{}, err
	}
	response, err := operation()
	if err != nil {
		return nil, strictEntryPointState{}, strictEntryPointState{}, strictEntryPointStateDiff{}, err
	}
	after, err := strictSchedulingDenialTargetedSnapshot(ctx, state)
	if err != nil {
		return nil, strictEntryPointState{}, strictEntryPointState{}, strictEntryPointStateDiff{}, err
	}
	return response, before, after, strictEntryPointDiff(ctx, t, state.endpoints, before, after), nil
}

func strictSchedulingDenialReadDefault(ctx context.Context, endpoint *strictSchedulingDenialEndpoint) (strictDefaultCalendarState, error) {
	state := strictDefaultCalendarState{}
	response, root, err := strictEntryPointPropfind(ctx, endpoint.client, endpoint.inbox, "0", `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return state, err
	}
	target, err := strictEntryPointSingleResponse(root, endpoint.inbox)
	if err != nil {
		return state, err
	}
	property := strictXMLProperty(target, caldavNamespace, "schedule-default-calendar-URL", http.StatusOK)
	if property == nil {
		if strictXMLProperty(target, caldavNamespace, "schedule-default-calendar-URL", http.StatusNotFound) != nil {
			return state, nil
		}
		return state, fmt.Errorf("schedule-default-calendar-URL propstat is missing")
	}
	state.Present = true
	hrefs := strictXMLChildren(property, davNamespace, "href")
	if len(hrefs) == 0 {
		return state, nil
	}
	if len(hrefs) != 1 {
		return state, fmt.Errorf("schedule-default-calendar-URL has %d hrefs", len(hrefs))
	}
	value, err := strictEntryPointResponseHref(endpoint.client, response, hrefs[0])
	if err != nil {
		return state, err
	}
	state.Href = value
	return state, nil
}

func strictSchedulingDenialDefaultPatch(endpoint *strictSchedulingDenialEndpoint, state strictDefaultCalendarState) []byte {
	if !state.Present {
		return []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:remove><D:prop><C:schedule-default-calendar-URL/></D:prop></D:remove></D:propertyupdate>`)
	}
	href := ""
	if state.Href != "" {
		var escaped strings.Builder
		_ = xml.EscapeText(&escaped, []byte(state.Href))
		href = `<D:href>` + escaped.String() + `</D:href>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop><C:schedule-default-calendar-URL>` + href + `</C:schedule-default-calendar-URL></D:prop></D:set></D:propertyupdate>`)
}

func strictSchedulingDenialPatchDefault(ctx context.Context, state *strictSchedulingDenialMatrixState, t *harness.T, endpoint *strictSchedulingDenialEndpoint, key string, wanted strictDefaultCalendarState, label string) error {
	before, err := strictSchedulingDenialReadDefault(ctx, endpoint)
	if err != nil {
		return err
	}
	var fullBefore strictEntryPointState
	if wanted.Present && strictDefaultCalendarSameState(before, wanted) || !wanted.Present && !before.Present {
		return nil
	}
	fullBefore, err = strictEntryPointSnapshot(ctx, state.endpoints)
	if err != nil {
		return err
	}
	response, err := endpoint.client.Do(ctx, client.Request{Method: "PROPPATCH", Path: strictDefaultCalendarRequestPath(endpoint.inbox), Body: strictSchedulingDenialDefaultPatch(endpoint, wanted), Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	accepted := response.Status == http.StatusMultiStatus
	refused := response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented
	if accepted {
		root, parseErr := strictParseXML(response.Body)
		if parseErr != nil {
			return parseErr
		}
		target, singleErr := strictEntryPointSingleResponse(root, endpoint.inbox)
		if singleErr != nil {
			return singleErr
		}
		accepted = false
		for _, propstat := range strictXMLChildren(target, davNamespace, "propstat") {
			property := strictXMLFirst(propstat, davNamespace, "prop")
			if strictXMLFirst(property, caldavNamespace, "schedule-default-calendar-URL") == nil {
				continue
			}
			code, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
			if statusErr != nil {
				return statusErr
			}
			if code == http.StatusOK {
				accepted = true
			} else if code == http.StatusForbidden || code == http.StatusConflict || code == http.StatusFailedDependency || code == http.StatusMethodNotAllowed || code == http.StatusNotImplemented {
				refused = true
			} else {
				return fmt.Errorf("%s returned propstat HTTP %d", label, code)
			}
		}
	}
	if !accepted && !refused {
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	after, readErr := strictSchedulingDenialReadDefault(ctx, endpoint)
	if readErr != nil {
		return readErr
	}
	if refused {
		fullAfter, snapshotErr := strictEntryPointSnapshot(ctx, state.endpoints)
		if snapshotErr != nil {
			return snapshotErr
		}
		diff := strictEntryPointDiff(ctx, t, state.endpoints, fullBefore, fullAfter)
		if !strictDefaultCalendarSameState(before, after) || !strictEntryPointClean(diff) {
			state.defaultOriginal[key] = before
			state.defaultActive[key] = true
			t.Errorf("%s refusal changed state", label)
			return fmt.Errorf("%s refusal changed state", label)
		}
		return strictACEvaluationSkipf("%s was refused without mutation", label)
	}
	state.defaultOriginal[key] = before
	state.defaultActive[key] = true
	if !strictDefaultCalendarSameState(after, wanted) {
		t.Errorf("%s read-back state = %+v, want %+v", label, after, wanted)
		return fmt.Errorf("%s default calendar read-back differs", label)
	}
	return nil
}

func strictSchedulingDenialRestoreDefault(ctx context.Context, state *strictSchedulingDenialMatrixState, t *harness.T, endpoint *strictSchedulingDenialEndpoint, key, label string) error {
	if !state.defaultActive[key] {
		return nil
	}
	original := state.defaultOriginal[key]
	if err := strictSchedulingDenialPatchDefault(ctx, state, t, endpoint, key, original, label); err != nil {
		return err
	}
	state.defaultActive[key] = false
	return nil
}

func strictSchedulingDenialReadComponents(ctx context.Context, cl *client.Client, calendar string) (map[string]bool, bool, error) {
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(calendar), Body: dav.PropfindBody(false, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, false, err
	}
	if response.Status != http.StatusMultiStatus {
		return nil, false, fmt.Errorf("component PROPFIND %s returned HTTP %d", calendar, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, false, err
	}
	target := strictXMLResponse(root, calendar)
	if target == nil {
		return nil, false, fmt.Errorf("component PROPFIND omitted %s", calendar)
	}
	property := strictXMLProperty(target, caldavNamespace, "supported-calendar-component-set", http.StatusOK)
	if property == nil {
		if strictXMLProperty(target, caldavNamespace, "supported-calendar-component-set", http.StatusNotFound) != nil {
			return map[string]bool{}, false, nil
		}
		return nil, false, fmt.Errorf("supported-calendar-component-set propstat is missing")
	}
	components := map[string]bool{}
	for _, component := range strictXMLChildren(property, caldavNamespace, "comp") {
		name := strings.ToUpper(strictXMLAttr(component, "", "name"))
		if name != "" {
			components[name] = true
		}
	}
	return components, true, nil
}

func strictSchedulingDenialCalendarOpaque(ctx context.Context, cl *client.Client, calendar string) (bool, error) {
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(calendar), Body: dav.PropfindBody(false, `<C:schedule-calendar-transp xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return false, err
	}
	if response.Status != http.StatusMultiStatus {
		return false, fmt.Errorf("transparency PROPFIND returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return false, err
	}
	target := strictXMLResponse(root, calendar)
	if target == nil {
		return false, fmt.Errorf("transparency PROPFIND omitted %s", calendar)
	}
	property := strictXMLProperty(target, caldavNamespace, "schedule-calendar-transp", http.StatusOK)
	if property == nil {
		return true, nil
	}
	switch strings.ToUpper(strings.TrimSpace(strictXMLText(property))) {
	case "OPAQUE":
		return true, nil
	case "TRANSPARENT":
		return false, nil
	default:
		return false, fmt.Errorf("schedule-calendar-transp is invalid")
	}
}

func (s *strictSchedulingDenialMatrixState) createCalendar(ctx context.Context, t *harness.T, first bool) error {
	endpoint, entryPoint, _ := strictSchedulingDenialEndpointState(s, first)
	calendar := fixtures.JoinPath(strictDefaultCalendarRequestPath(endpoint.home), t.Fixtures.Path("strict-scheduling-denial"))
	entryPoint.track(calendar)
	if first {
		t.Fixtures.Track(calendar)
	}
	response, _, diff, err := strictEntryPointCaptureAround(ctx, t, s.endpoints, func() (*client.Response, error) {
		return endpoint.client.Do(ctx, client.Request{Method: "MKCALENDAR", Path: calendar, Body: dav.MkcalendarBody("strict-scheduling-denial", "VEVENT", "VTODO", "VFREEBUSY"), NoRedirect: true})
	})
	if err != nil {
		return err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented || response.Status == http.StatusUnsupportedMediaType {
		if !strictEntryPointClean(diff) {
			t.Errorf("19d.34e refused MKCALENDAR changed state")
			return fmt.Errorf("19d.34e refused MKCALENDAR changed state")
		}
		return strictACEvaluationSkipf("fixture MKCALENDAR returned HTTP %d without mutation", response.Status)
	}
	if response.Status != http.StatusCreated {
		return fmt.Errorf("fixture MKCALENDAR returned HTTP %d", response.Status)
	}
	if first {
		s.firstCalendar = calendar
	} else {
		s.secondCalendar = calendar
	}
	components, present, err := strictSchedulingDenialReadComponents(ctx, endpoint.client, calendar)
	if err != nil {
		return err
	}
	key := "second"
	if first {
		key = "first"
	}
	s.components[key] = components
	s.componentsPresent[key] = present
	return nil
}

func (s *strictSchedulingDenialMatrixState) setup(ctx context.Context, t *harness.T) error {
	for _, first := range []bool{true, false} {
		if err := s.createCalendar(ctx, t, first); err != nil {
			return err
		}
	}
	for _, first := range []bool{true, false} {
		endpoint, _, calendar := strictSchedulingDenialEndpointState(s, first)
		key := "second"
		if first {
			key = "first"
		}
		if err := strictSchedulingDenialPatchDefault(ctx, s, t, endpoint, key, strictDefaultCalendarState{Present: true, Href: calendar}, "19d.34e "+key+" default calendar setup"); err != nil {
			return err
		}
	}
	return nil
}

func (s *strictSchedulingDenialMatrixState) cleanup(ctx context.Context, t *harness.T) {
	if s.deliveryACL != nil {
		if err := s.deliveryACL.restore(ctx, t, "19d.34e outbox delivery ACL cleanup"); err != nil {
			t.Errorf("19d.34e outbox delivery ACL cleanup: %v", err)
		}
	}
	if s.calendarACL != nil {
		if err := s.calendarACL.restore(ctx, t, "19d.34e fixture calendar ACL cleanup"); err != nil {
			t.Errorf("19d.34e fixture calendar ACL cleanup: %v", err)
		}
	}
	for _, first := range []bool{false, true} {
		endpoint, _, _ := strictSchedulingDenialEndpointState(s, first)
		key := "second"
		if first {
			key = "first"
		}
		if err := strictSchedulingDenialRestoreDefault(ctx, s, t, endpoint, key, "19d.34e "+key+" default calendar cleanup"); err != nil {
			t.Errorf("19d.34e %s default calendar cleanup: %v", key, err)
		}
	}
	cleanup := func() {
		strictEntryPointCleanup(ctx, t, s.second.client, s.secondTracker, "19d.34e second user")
		strictEntryPointCleanup(ctx, t, s.first.client, s.firstTracker, "19d.34e first user")
	}
	cleanup()
	residual, err := strictEntryPointSnapshot(ctx, s.endpoints)
	if err != nil {
		t.Errorf("19d.34e residual snapshot: %v", err)
		return
	}
	strictEntryPointDiff(ctx, t, s.endpoints, s.initial, residual)
	cleanup()
	final, err := strictEntryPointSnapshot(ctx, s.endpoints)
	if err != nil {
		t.Errorf("19d.34e final snapshot: %v", err)
		return
	}
	strictEntryPointExpectUnchanged(t, "19d.34e cleanup", strictEntryPointDiff(ctx, t, s.endpoints, s.initial, final))
}

func (s *strictSchedulingDenialMatrixState) ensureCalendarACL(ctx context.Context, t *harness.T) error {
	if s.calendarACLChecked {
		return s.calendarACLErr
	}
	s.calendarACLChecked = true
	controller, err := strictSchedulingDenialNewACL(ctx, t, s.first, s.second, s.firstCalendar, false, "19d.34e fixture calendar")
	if err != nil {
		s.calendarACLErr = err
		return err
	}
	s.calendarACL = controller
	if err := controller.apply(ctx, t, []strictACEvaluationKey{strictSchedulingDenialDAVKey("write")}, "19d.34e fixture calendar write grant"); err != nil {
		s.calendarACLErr = err
		return err
	}
	return nil
}

func (s *strictSchedulingDenialMatrixState) ensureDeliveryACL(ctx context.Context, t *harness.T) error {
	if s.deliveryACLChecked {
		return s.deliveryACLErr
	}
	s.deliveryACLChecked = true
	controller, err := strictSchedulingDenialNewACL(ctx, t, s.second, s.first, s.second.inbox, true, "19d.34e outbox delivery")
	if err != nil {
		s.deliveryACLErr = err
		return err
	}
	s.deliveryACL = controller
	if err := controller.apply(ctx, t, []strictACEvaluationKey{strictSchedulingDenialBranch("inbox")}, "19d.34e outbox delivery grant"); err != nil {
		s.deliveryACLErr = err
		return err
	}
	return nil
}

func (s *strictSchedulingDenialMatrixState) componentEnabled(first bool, component string) bool {
	key := "second"
	if first {
		key = "first"
	}
	return !s.componentsPresent[key] || s.components[key][component]
}

func (s *strictSchedulingDenialMatrixState) createBaseline(ctx context.Context, t *harness.T, component, organizer, attendee string, organizerFirst bool, agent string) (resultFixture *strictSchedulingDenialFixture, resultErr error) {
	organizerEndpoint, organizerEntry, organizerCalendar := strictSchedulingDenialEndpointState(s, organizerFirst)
	fixture := &strictSchedulingDenialFixture{component: component, uid: fmt.Sprintf("strict-denial-baseline-%x@caldavtest.local", t.Fixtures.RNG().Uint64()), organizer: organizer, attendee: attendee}
	fixture.sourcePath = fixtures.JoinPath(organizerCalendar, fmt.Sprintf("baseline-%x.ics", t.Fixtures.RNG().Uint64()))
	organizerEntry.track(fixture.sourcePath)
	body := strictSchedulingMatrixSourceBody(component, fixture.uid, organizer, attendee, "Denial baseline")
	if agent != "SERVER" {
		var err error
		body, err = strictForceSendSetParameter(body, "ATTENDEE", attendee, "SCHEDULE-AGENT", agent)
		if err != nil {
			return nil, err
		}
	}
	if agent == "SERVER" {
		attendeeEndpoint, _, _ := strictSchedulingDenialEndpointState(s, !organizerFirst)
		controller, err := strictSchedulingDenialNewACL(ctx, t, attendeeEndpoint, organizerEndpoint, attendeeEndpoint.inbox, true, "19d.34e baseline delivery")
		if err != nil {
			return nil, err
		}
		if err := controller.apply(ctx, t, []strictACEvaluationKey{strictSchedulingDenialBranch("inbox")}, "19d.34e baseline delivery grant"); err != nil {
			return nil, err
		}
		defer func() {
			if err := controller.restore(ctx, t, "19d.34e baseline delivery restore"); err != nil {
				if resultErr == nil {
					resultFixture = nil
					resultErr = err
				} else {
					t.Errorf("19d.34e baseline delivery restore: %v", err)
				}
			}
		}()
	}
	response, _, after, diff, err := strictSchedulingDenialCapture(ctx, s, t, func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, organizerEndpoint.client, fixture.sourcePath, body)
	})
	if err != nil {
		return nil, err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		if !strictEntryPointClean(diff) {
			t.Errorf("19d.34e refused baseline changed state")
			return nil, fmt.Errorf("19d.34e refused baseline changed state")
		}
		return nil, strictACEvaluationSkipf("baseline PUT returned HTTP %d without mutation", response.Status)
	}
	label := "19d.34e " + component + " baseline"
	valid := strictSchedulingDenialExpectStatus(t, label, response, http.StatusCreated)
	valid = strictEntryPointExpectMembership(t, label, diff) && valid
	organizerDiff := diff.second
	attendeeDiff := diff.first
	if organizerFirst {
		organizerDiff = diff.first
		attendeeDiff = diff.second
	}
	href, ok := strictEntryPointEffectHref(t, label+" source", organizerDiff.calendar, strictSchedulingMatrixAdded)
	valid = ok && strictDefaultCalendarHref(href) == strictDefaultCalendarHref(fixture.sourcePath) && valid
	wantEffect := strictSchedulingMatrixAdded
	wantMessages := 1
	if agent != "SERVER" {
		wantEffect = strictSchedulingMatrixNoEffect
		wantMessages = 0
	}
	delivered, ok := strictEntryPointEffectHref(t, label+" delivery", attendeeDiff.calendar, wantEffect)
	valid = ok && valid
	message, ok := strictEntryPointAdditionHref(t, label+" inbox", attendeeDiff.inbox, wantMessages)
	valid = ok && valid
	if organizerFirst {
		_, ok = strictEntryPointAdditionHref(t, label+" organizer inbox", diff.first.inbox, 0)
	} else {
		_, ok = strictEntryPointAdditionHref(t, label+" organizer inbox", diff.second.inbox, 0)
	}
	valid = ok && valid
	_, ok = strictEntryPointAdditionHref(t, label+" first outbox", diff.first.outbox, 0)
	valid = ok && valid
	_, ok = strictEntryPointAdditionHref(t, label+" second outbox", diff.second.outbox, 0)
	valid = ok && valid
	if message != "" {
		body := after.first.inbox[message]
		if organizerFirst {
			body = after.second.inbox[message]
		}
		method := strictSchedulingMatrixVerifyMessage(t, label+" message", body, component, fixture.uid, organizer, attendee, []string{"REQUEST"}, "")
		valid = method == "REQUEST" && valid
	}
	if delivered != "" {
		fixture.deliveredPath = delivered
		fixture.deliveredBody = after.first.calendars[delivered]
		if organizerFirst {
			fixture.deliveredBody = after.second.calendars[delivered]
		}
	}
	stored, err := strictSchedulingMatrixGet(ctx, organizerEndpoint.client, fixture.sourcePath, http.StatusOK)
	if err != nil {
		return nil, err
	}
	fixture.sourceBody = stored
	if !valid {
		return nil, fmt.Errorf("%s failed", label)
	}
	return fixture, nil
}

func (s *strictSchedulingDenialMatrixState) ensureBusy(ctx context.Context, t *harness.T, first bool) error {
	key := "second"
	if first {
		key = "first"
	}
	if s.busy[key] != nil {
		return nil
	}
	if !s.componentEnabled(first, "VEVENT") {
		return strictACEvaluationSkipf("%s free-busy fixture requires VEVENT", key)
	}
	endpoint, entryPoint, calendar := strictSchedulingDenialEndpointState(s, first)
	opaque, err := strictSchedulingDenialCalendarOpaque(ctx, endpoint.client, calendar)
	if err != nil {
		return err
	}
	if !opaque {
		return strictACEvaluationSkipf("%s fixture calendar is transparent", key)
	}
	fixture := &strictSchedulingDenialFixture{component: "VEVENT", uid: fmt.Sprintf("strict-denial-busy-%x@caldavtest.local", t.Fixtures.RNG().Uint64())}
	fixture.sourcePath = fixtures.JoinPath(calendar, fmt.Sprintf("busy-%x.ics", t.Fixtures.RNG().Uint64()))
	entryPoint.track(fixture.sourcePath)
	body := strictSchedulingMatrixBusyBody(fixture.uid)
	response, _, _, diff, err := strictSchedulingDenialCapture(ctx, s, t, func() (*client.Response, error) {
		return strictSchedulingMatrixPut(ctx, endpoint.client, fixture.sourcePath, body)
	})
	if err != nil {
		return err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		if !strictEntryPointClean(diff) {
			return fmt.Errorf("19d.34e refused busy fixture changed state")
		}
		return strictACEvaluationSkipf("busy fixture PUT returned HTTP %d without mutation", response.Status)
	}
	if !strictSchedulingDenialExpectStatus(t, "19d.34e busy fixture", response, http.StatusCreated) || !strictEntryPointExpectMembership(t, "19d.34e busy fixture", diff) {
		return fmt.Errorf("19d.34e busy fixture failed")
	}
	endpointDiff := diff.second
	if first {
		endpointDiff = diff.first
	}
	href, ok := strictEntryPointEffectHref(t, "19d.34e busy fixture calendar", endpointDiff.calendar, strictSchedulingMatrixAdded)
	if !ok || strictDefaultCalendarHref(href) != strictDefaultCalendarHref(fixture.sourcePath) {
		return fmt.Errorf("19d.34e busy fixture calendar effect differs")
	}
	s.busy[key] = fixture
	return nil
}

func strictSchedulingDenialTarget(state *strictSchedulingDenialMatrixState, profile strictSchedulingDenialProfile) (*strictSchedulingDenialEndpoint, *strictSchedulingDenialEndpoint, string) {
	if profile.cell.collection == "outbox" {
		return state.first, state.second, state.first.outbox
	}
	if profile.cell.method == "REPLY" {
		return state.second, state.first, state.second.inbox
	}
	return state.first, state.second, state.first.inbox
}

func strictSchedulingDenialDirection(state *strictSchedulingDenialMatrixState, profile strictSchedulingDenialProfile) (bool, string, string) {
	if profile.cell.collection == "outbox" && profile.cell.method != "REPLY" {
		return true, state.first.address, state.second.address
	}
	return false, state.second.address, state.first.address
}

func strictSchedulingDenialCleanupSince(ctx context.Context, cl *client.Client, tracker *strictEntryPointTracker, start int, label string) error {
	var first error
	for index := len(tracker.paths) - 1; index >= start; index-- {
		if err := strictImplicitFailureDelete(ctx, cl, tracker.paths[index]); err != nil && first == nil {
			first = fmt.Errorf("%s %s: %w", label, tracker.paths[index], err)
		}
	}
	return first
}

func strictSchedulingDenialTruncateTracker(tracker *strictEntryPointTracker, size int) {
	tracker.paths = tracker.paths[:size]
	tracker.seen = map[string]bool{}
	for _, path := range tracker.paths {
		tracker.seen[path] = true
	}
}

func (s *strictSchedulingDenialMatrixState) cleanupProfile(ctx context.Context, t *harness.T, before strictEntryPointState, firstMark, secondMark int, label string) error {
	firstErr := strictSchedulingDenialCleanupSince(ctx, s.second.client, s.secondTracker, secondMark, label+" second")
	if err := strictSchedulingDenialCleanupSince(ctx, s.first.client, s.firstTracker, firstMark, label+" first"); firstErr == nil {
		firstErr = err
	}
	residual, err := strictSchedulingDenialTargetedSnapshot(ctx, s)
	if err != nil {
		return err
	}
	strictEntryPointDiff(ctx, t, s.endpoints, before, residual)
	if err := strictSchedulingDenialCleanupSince(ctx, s.second.client, s.secondTracker, secondMark, label+" residual second"); firstErr == nil {
		firstErr = err
	}
	if err := strictSchedulingDenialCleanupSince(ctx, s.first.client, s.firstTracker, firstMark, label+" residual first"); firstErr == nil {
		firstErr = err
	}
	final, err := strictSchedulingDenialTargetedSnapshot(ctx, s)
	if err != nil {
		return err
	}
	diff := strictEntryPointDiff(ctx, t, s.endpoints, before, final)
	clean := strictEntryPointClean(diff)
	valid := strictEntryPointExpectUnchanged(t, label+" cleanup", diff)
	if clean && firstErr == nil {
		strictSchedulingDenialTruncateTracker(s.firstTracker, firstMark)
		strictSchedulingDenialTruncateTracker(s.secondTracker, secondMark)
	}
	if firstErr != nil {
		return firstErr
	}
	if !valid {
		return fmt.Errorf("%s cleanup left residual state", label)
	}
	return nil
}

func strictSchedulingDenialInitializeMatrix(ctx context.Context, t *harness.T) (*strictSchedulingDenialMatrixState, error) {
	first, _, err := strictSchedulingDenialDiscover(ctx, t, t.Client, "19d.34e first")
	if err != nil {
		return nil, err
	}
	second, _, err := strictSchedulingDenialDiscover(ctx, t, t.Client2, "19d.34e second")
	if err != nil {
		return nil, err
	}
	state := strictSchedulingDenialNewMatrixState(first, second)
	state.initial, err = strictEntryPointSnapshot(ctx, state.endpoints)
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			state.cleanup(cleanupCtx, t)
		}
	}()
	if err := state.setup(ctx, t); err != nil {
		if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) {
			return nil, harness.NotApplicablef("19d.34e matrix setup: %v", err)
		}
		return nil, err
	}
	complete = true
	return state, nil
}

func strictSchedulingDenialRunMatrix(ctx context.Context, t *harness.T) error {
	state, err := strictSchedulingDenialInitializeMatrix(ctx, t)
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		state.cleanup(cleanupCtx, t)
	}()
	ran := 0
	skipped := 0
	for _, profile := range strictSchedulingDenialProfiles() {
		if profile.cell.component == "VFREEBUSY" {
			busyFirst := profile.cell.collection == "inbox"
			if !state.componentEnabled(busyFirst, "VEVENT") {
				t.Notef("19d.34e %s skipped: VEVENT is not advertised for the free-busy fixture", strictSchedulingDenialLabel(profile))
				skipped++
				continue
			}
		} else if !state.componentEnabled(true, profile.cell.component) || !state.componentEnabled(false, profile.cell.component) {
			t.Notef("19d.34e %s skipped: component is not advertised on both fixture calendars", strictSchedulingDenialLabel(profile))
			skipped++
			continue
		}
		if profile.cell.collection == "outbox" {
			if err := state.ensureDeliveryACL(ctx, t); err != nil {
				if strictACEvaluationIsSkip(err) {
					t.Notef("19d.34e %s skipped: %v", strictSchedulingDenialLabel(profile), err)
					skipped++
					continue
				}
				return err
			}
		}
		if profile.cell.collection == "outbox" && profile.cell.component != "VFREEBUSY" {
			if err := state.ensureCalendarACL(ctx, t); err != nil {
				if strictACEvaluationIsSkip(err) {
					t.Notef("19d.34e %s skipped: %v", strictSchedulingDenialLabel(profile), err)
					skipped++
					continue
				}
				return err
			}
		}
		if profile.cell.component == "VFREEBUSY" {
			busyFirst := profile.cell.collection == "inbox"
			if err := state.ensureBusy(ctx, t, busyFirst); err != nil {
				if strictACEvaluationIsSkip(err) {
					t.Notef("19d.34e %s skipped: %v", strictSchedulingDenialLabel(profile), err)
					skipped++
					continue
				}
				return err
			}
		}
		err := state.runProfile(ctx, t, profile)
		if strictACEvaluationIsSkip(err) {
			t.Notef("19d.34e %s skipped: %v", strictSchedulingDenialLabel(profile), err)
			skipped++
			continue
		}
		if err != nil {
			return err
		}
		ran++
	}
	t.Notef("19d.34e denial matrix ran %d profiles and reduced %d profiles", ran, skipped)
	if ran == 0 {
		return harness.NotApplicablef("19d.34e no privilege operation profile could be isolated")
	}
	return nil
}
