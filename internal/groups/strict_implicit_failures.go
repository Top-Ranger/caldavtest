package groups

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictImplicitFailureProbe struct {
	name         string
	precondition string
	contentType  string
	version      string
	component    string
	malformed    bool
	method       bool
	changeUID    bool
}

type strictImplicitFailureEndpoints struct {
	organizer *strictAgentEndpoint
	recipient *strictAgentEndpoint
}

type strictImplicitFailureState struct {
	organizer strictAgentSnapshot
	recipient strictAgentSnapshot
}

func strictImplicitFailureSemanticLines(body []byte) []string {
	lines := ical.Unfold(string(body))
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	sort.Strings(lines)
	return lines
}

func strictImplicitFailureSemanticEqual(a, b []byte) bool {
	first := strictImplicitFailureSemanticLines(a)
	second := strictImplicitFailureSemanticLines(b)
	if len(first) != len(second) {
		return false
	}
	for i := range first {
		if first[i] != second[i] {
			return false
		}
	}
	return true
}

func strictImplicitFailureDiff(t *harness.T, endpoint *strictAgentEndpoint, before, after map[string][]byte) strictForceSendChanges {
	track := t.Fixtures.Track
	if endpoint.secondUser && endpoint.trackSecond != nil {
		track = endpoint.trackSecond
	}
	var changes strictForceSendChanges
	for href, afterBody := range after {
		beforeBody, exists := before[href]
		if !exists {
			track(href)
			changes.added = append(changes.added, href)
			continue
		}
		if !strictImplicitFailureSemanticEqual(beforeBody, afterBody) {
			changes.changed = append(changes.changed, href)
		}
	}
	for href := range before {
		if _, exists := after[href]; !exists {
			changes.removed = append(changes.removed, href)
		}
	}
	sort.Strings(changes.added)
	sort.Strings(changes.changed)
	sort.Strings(changes.removed)
	return changes
}

func strictImplicitFailureRequired(f *discovery.Features) bool {
	return strictDefaultCalendarRequired(f) && f.HasSecondUser && len(f.CalendarUserAddresses) > 0
}

func strictImplicitFailurePropfind(ctx context.Context, cl *client.Client, path, property string) (*strictXMLNode, error) {
	requestPath := strictDefaultCalendarRequestPath(path)
	resp, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: requestPath,
		Body: dav.PropfindBody(false, property), Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("PROPFIND %s returned HTTP %d", requestPath, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, err
	}
	canonical := strictDefaultCalendarHref(path)
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if strictDefaultCalendarHref(href) == canonical {
			return response, nil
		}
	}
	return nil, fmt.Errorf("PROPFIND %s response missing", requestPath)
}

func strictImplicitFailureComponents(ctx context.Context, cl *client.Client, calendar string) (map[string]bool, bool, error) {
	response, err := strictImplicitFailurePropfind(ctx, cl, calendar, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, false, err
	}
	property := strictXMLProperty(response, caldavNamespace, "supported-calendar-component-set", 200)
	if property == nil {
		if strictXMLProperty(response, caldavNamespace, "supported-calendar-component-set", 404) != nil {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("supported-calendar-component-set propstat missing")
	}
	components := map[string]bool{}
	for _, component := range strictXMLChildren(property, caldavNamespace, "comp") {
		name := strings.ToUpper(strictXMLAttr(component, "", "name"))
		if name != "" {
			components[name] = true
		}
	}
	if len(components) == 0 {
		return nil, false, fmt.Errorf("supported-calendar-component-set is empty")
	}
	return components, true, nil
}

func strictImplicitFailureMediaTypes(ctx context.Context, cl *client.Client, calendar string) ([]strictCalendarMedia, error) {
	response, err := strictImplicitFailurePropfind(ctx, cl, calendar, `<C:supported-calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, err
	}
	property := strictXMLProperty(response, caldavNamespace, "supported-calendar-data", 200)
	if property == nil {
		if strictXMLProperty(response, caldavNamespace, "supported-calendar-data", 404) != nil {
			return []strictCalendarMedia{{contentType: "text/calendar", version: "2.0"}}, nil
		}
		return nil, fmt.Errorf("supported-calendar-data propstat missing")
	}
	var media []strictCalendarMedia
	for _, data := range strictXMLChildren(property, caldavNamespace, "calendar-data") {
		contentType := strictXMLAttr(data, "", "content-type")
		if contentType == "" {
			contentType = "text/calendar"
		}
		version := strictXMLAttr(data, "", "version")
		if version == "" {
			version = "2.0"
		}
		media = append(media, strictCalendarMedia{contentType: contentType, version: version})
	}
	if len(media) == 0 {
		return nil, fmt.Errorf("supported-calendar-data is empty")
	}
	return media, nil
}

func strictImplicitFailureSnapshot(ctx context.Context, t *harness.T, endpoints *strictImplicitFailureEndpoints) (strictImplicitFailureState, error) {
	organizer, err := endpoints.organizer.snapshot(ctx, t)
	if err != nil {
		return strictImplicitFailureState{}, err
	}
	recipient, err := endpoints.recipient.snapshot(ctx, t)
	if err != nil {
		return strictImplicitFailureState{}, err
	}
	return strictImplicitFailureState{organizer: organizer, recipient: recipient}, nil
}

func strictImplicitFailureNoChanges(t *harness.T, label string, changes strictForceSendChanges) bool {
	if len(changes.added) == 0 && len(changes.changed) == 0 && len(changes.removed) == 0 {
		return true
	}
	t.Errorf("%s: state changed: added=%q changed=%q removed=%q", label, changes.added, changes.changed, changes.removed)
	return false
}

func strictImplicitFailureExpectUnchanged(t *harness.T, label string, endpoints *strictImplicitFailureEndpoints, before, after strictImplicitFailureState) bool {
	valid := true
	for _, check := range []struct {
		label   string
		changes strictForceSendChanges
	}{
		{label: "organizer calendar", changes: strictImplicitFailureDiff(t, endpoints.organizer, before.organizer.calendar, after.organizer.calendar)},
		{label: "organizer inbox", changes: strictImplicitFailureDiff(t, endpoints.organizer, before.organizer.inbox, after.organizer.inbox)},
		{label: "recipient calendar", changes: strictImplicitFailureDiff(t, endpoints.recipient, before.recipient.calendar, after.recipient.calendar)},
		{label: "recipient inbox", changes: strictImplicitFailureDiff(t, endpoints.recipient, before.recipient.inbox, after.recipient.inbox)},
	} {
		if !strictImplicitFailureNoChanges(t, label+" "+check.label, check.changes) {
			valid = false
		}
	}
	return valid
}

func strictImplicitFailurePut(ctx context.Context, t *harness.T, path string, body []byte, contentType string) (*client.Response, error) {
	return t.Client2.Do(ctx, client.Request{
		Method: "PUT", Path: strictDefaultCalendarRequestPath(path), Body: body,
		Headers: map[string]string{"Content-Type": contentType},
	})
}

func strictImplicitFailureGet(ctx context.Context, t *harness.T, path string) (*client.Response, error) {
	return t.Client2.Do(ctx, client.Request{Method: "GET", Path: strictDefaultCalendarRequestPath(path)})
}

func strictImplicitFailureValidPut(ctx context.Context, t *harness.T, endpoints *strictImplicitFailureEndpoints, label, path, uid, organizer, attendee string, body []byte) error {
	before, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	resp, err := strictImplicitFailurePut(ctx, t, path, body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	if endpoints.organizer.trackSecond != nil {
		endpoints.organizer.trackSecond(path)
	}
	after, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	valid := strictExpectStatus(t, label+" response", resp, 201)
	organizerCalendar := strictImplicitFailureDiff(t, endpoints.organizer, before.organizer.calendar, after.organizer.calendar)
	organizerInbox := strictImplicitFailureDiff(t, endpoints.organizer, before.organizer.inbox, after.organizer.inbox)
	recipientCalendar := strictImplicitFailureDiff(t, endpoints.recipient, before.recipient.calendar, after.recipient.calendar)
	recipientInbox := strictImplicitFailureDiff(t, endpoints.recipient, before.recipient.inbox, after.recipient.inbox)
	if len(organizerCalendar.added) != 1 || strictDefaultCalendarHref(organizerCalendar.added[0]) != strictDefaultCalendarHref(path) || len(organizerCalendar.changed) != 0 || len(organizerCalendar.removed) != 0 {
		t.Errorf("%s: organizer calendar changes = added %q changed %q removed %q, want only %s", label, organizerCalendar.added, organizerCalendar.changed, organizerCalendar.removed, path)
		valid = false
	}
	if !strictImplicitFailureNoChanges(t, label+" organizer inbox", organizerInbox) {
		valid = false
	}
	if len(recipientCalendar.added) != 1 || len(recipientCalendar.changed) != 0 || len(recipientCalendar.removed) != 0 {
		t.Errorf("%s: recipient calendar changes = added %q changed %q removed %q, want one addition", label, recipientCalendar.added, recipientCalendar.changed, recipientCalendar.removed)
		valid = false
	}
	if len(recipientInbox.added) != 1 || len(recipientInbox.changed) != 0 || len(recipientInbox.removed) != 0 {
		t.Errorf("%s: recipient inbox changes = added %q changed %q removed %q, want one addition", label, recipientInbox.added, recipientInbox.changed, recipientInbox.removed)
		valid = false
	}
	stored, err := strictImplicitFailureGet(ctx, t, path)
	if err != nil {
		return err
	}
	if stored.Status != 200 {
		t.Errorf("%s: source GET returned HTTP %d, want 200", label, stored.Status)
		valid = false
	} else {
		if !strictSchedulingMatrixVerifyStored(t, label+" source", stored.Body, "VEVENT", uid, organizer, attendee, 1) {
			valid = false
		}
		if !strictSchedulingMatrixExpectProperty(t, label+" source", stored.Body, "VEVENT", "SUMMARY", "Implicit failure baseline") {
			valid = false
		}
		if !strictSchedulingMatrixExpectStatus(t, label+" source status", stored.Body, "VEVENT", "ATTENDEE", attendee, nil, true) {
			valid = false
		}
	}
	if len(recipientInbox.added) == 1 {
		message := after.recipient.inbox[recipientInbox.added[0]]
		if strictSchedulingMatrixVerifyMessage(t, label+" message", message, "VEVENT", uid, organizer, attendee, []string{"REQUEST"}, "") == "" {
			valid = false
		}
	}
	if len(recipientCalendar.added) == 1 {
		delivered := after.recipient.calendar[recipientCalendar.added[0]]
		if !strictSchedulingMatrixVerifyStored(t, label+" delivered object", delivered, "VEVENT", uid, organizer, attendee, 1) {
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("%s: valid implicit scheduling control failed", label)
	}
	return nil
}

func (p strictImplicitFailureProbe) payload(uid, organizer, attendee string, overwrite bool) []byte {
	component := p.component
	if component == "" {
		component = "VEVENT"
	}
	body := strictSchedulingMatrixSourceBody(component, uid, organizer, attendee, "Implicit failure "+p.name)
	if p.version != "" && p.version != "2.0" {
		body = []byte(strings.Replace(string(body), "VERSION:2.0", "VERSION:"+p.version, 1))
	}
	if p.malformed {
		body = []byte(strings.Replace(string(body), "DTSTART:20260202T090000Z", "DTSTART:not-a-date", 1))
	}
	if p.method {
		body = []byte(strings.Replace(string(body), "BEGIN:VCALENDAR\r\n", "BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\n", 1))
	}
	if p.changeUID && overwrite {
		body = []byte(strings.Replace(string(body), "UID:"+uid, "UID:"+uid+"-changed", 1))
	}
	return body
}

func strictImplicitFailureRunProbe(ctx context.Context, t *harness.T, endpoints *strictImplicitFailureEndpoints, calendar, organizer, attendee string, probe strictImplicitFailureProbe, overwrite bool) error {
	mode := "create"
	if overwrite {
		mode = "overwrite"
	}
	label := "19e.17a " + probe.name + " " + mode
	uid := fmt.Sprintf("strict-implicit-%s-%s-%x@caldavtest.local", probe.name, mode, t.Fixtures.RNG().Uint64())
	path := fixtures.JoinPath(calendar, probe.name+"-"+mode+".ics")
	contentType := probe.contentType
	if contentType == "" {
		contentType = "text/calendar; charset=utf-8"
	}
	var baseline []byte
	if overwrite || probe.precondition == "no-uid-conflict" {
		baselinePath := path
		if !overwrite {
			baselinePath = fixtures.JoinPath(calendar, probe.name+"-conflict.ics")
		}
		baselineBody := strictSchedulingMatrixSourceBody("VEVENT", uid, organizer, attendee, "Implicit failure baseline")
		if err := strictImplicitFailureValidPut(ctx, t, endpoints, label+" baseline", baselinePath, uid, organizer, attendee, baselineBody); err != nil {
			return err
		}
		stored, err := strictImplicitFailureGet(ctx, t, baselinePath)
		if err != nil {
			return err
		}
		if stored.Status != 200 {
			return fmt.Errorf("%s baseline GET returned HTTP %d", label, stored.Status)
		}
		baseline = stored.Body
	}
	before, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	resp, err := strictImplicitFailurePut(ctx, t, path, probe.payload(uid, organizer, attendee, overwrite), contentType)
	if err != nil {
		return err
	}
	if endpoints.organizer.trackSecond != nil {
		endpoints.organizer.trackSecond(path)
	}
	after, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	strictImplicitFailureExpectUnchanged(t, label, endpoints, before, after)
	strictExpectErrorIn(t, label+" rejection", resp, caldavNamespace, probe.precondition, 403, 409)
	if probe.precondition == "no-uid-conflict" {
		strictNoteConflictHref(t, label+" rejection", resp.Body, caldavNamespace, probe.precondition)
	}
	stored, err := strictImplicitFailureGet(ctx, t, path)
	if err != nil {
		return err
	}
	if overwrite {
		if stored.Status != 200 {
			t.Errorf("%s: overwrite target GET returned HTTP %d, want 200", label, stored.Status)
		} else if !strictImplicitFailureSemanticEqual(stored.Body, baseline) {
			t.Errorf("%s: rejected overwrite changed the baseline semantically", label)
		}
	} else if stored.Status != 404 {
		t.Errorf("%s: rejected create target GET returned HTTP %d, want 404", label, stored.Status)
	}
	return nil
}

func strictImplicitFailureDelete(ctx context.Context, cl *client.Client, path string) error {
	resp, err := cl.Do(ctx, client.Request{
		Method: "DELETE", Path: strictDefaultCalendarRequestPath(path),
		Headers: map[string]string{"Schedule-Reply": "F"},
	})
	if err != nil {
		return err
	}
	if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 {
		return fmt.Errorf("DELETE %s returned HTTP %d", path, resp.Status)
	}
	return nil
}

func strictImplicitFailureRun(ctx context.Context, t *harness.T) error {
	organizer, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	if organizer == "" {
		return fmt.Errorf("second-user calendar address is required: %w", fixtures.ErrUnsupported)
	}
	home, err := user2CalendarHome(ctx, t)
	if err != nil {
		return err
	}
	if home == "" {
		return fmt.Errorf("second-user calendar home is required: %w", fixtures.ErrUnsupported)
	}
	inbox, err := strictAgentUser2Inbox(ctx, t)
	if err != nil {
		return err
	}
	if inbox == "" {
		return fmt.Errorf("second-user scheduling inbox is required: %w", fixtures.ErrUnsupported)
	}
	attendee := t.Feats.CalendarUserAddresses[0]
	calendar := fixtures.JoinPath(strictDefaultCalendarRequestPath(home), t.Fixtures.Path("strict-implicit-failures"))
	secondSeen := map[string]bool{}
	var secondObjects []string
	trackSecond := func(href string) {
		canonical := strictDefaultCalendarHref(href)
		if canonical != "" && !secondSeen[canonical] {
			secondSeen[canonical] = true
			secondObjects = append(secondObjects, canonical)
		}
	}
	endpoints := &strictImplicitFailureEndpoints{
		organizer: &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true, trackSecond: trackSecond},
		recipient: &strictAgentEndpoint{client: t.Client, inbox: t.Feats.ScheduleInboxURL},
	}
	initial, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cleanupSecond := func() {
			for i := len(secondObjects) - 1; i >= 0; i-- {
				if err := strictImplicitFailureDelete(cleanupCtx, t.Client2, secondObjects[i]); err != nil {
					t.Errorf("second-user implicit failure cleanup %s: %v", secondObjects[i], err)
				}
			}
			if err := strictImplicitFailureDelete(cleanupCtx, t.Client2, calendar); err != nil {
				t.Errorf("second-user implicit failure calendar cleanup: %v", err)
			}
		}
		cleanupFirst := func() {
			created := t.Fixtures.Created()
			for i := len(created) - 1; i >= 0; i-- {
				if err := strictImplicitFailureDelete(cleanupCtx, t.Client, created[i]); err != nil {
					t.Errorf("first-user implicit failure cleanup %s: %v", created[i], err)
				}
			}
		}
		cleanupSecond()
		cleanupFirst()
		residual, residualErr := strictImplicitFailureSnapshot(cleanupCtx, t, endpoints)
		if residualErr != nil {
			t.Errorf("implicit failure residual snapshot: %v", residualErr)
		} else {
			strictImplicitFailureDiff(t, endpoints.organizer, initial.organizer.calendar, residual.organizer.calendar)
			strictImplicitFailureDiff(t, endpoints.organizer, initial.organizer.inbox, residual.organizer.inbox)
			strictImplicitFailureDiff(t, endpoints.recipient, initial.recipient.calendar, residual.recipient.calendar)
			strictImplicitFailureDiff(t, endpoints.recipient, initial.recipient.inbox, residual.recipient.inbox)
		}
		cleanupSecond()
		cleanupFirst()
		final, finalErr := strictImplicitFailureSnapshot(cleanupCtx, t, endpoints)
		if finalErr != nil {
			t.Errorf("implicit failure final snapshot: %v", finalErr)
		} else {
			strictImplicitFailureExpectUnchanged(t, "19e.17a cleanup", endpoints, initial, final)
		}
	}()
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "MKCALENDAR", Path: strictDefaultCalendarRequestPath(calendar),
		Body: dav.MkcalendarBody("strict-implicit-failures", "VEVENT"),
	})
	if err != nil {
		return err
	}
	if resp.Status == 403 || resp.Status == 405 || resp.Status == 409 || resp.Status == 415 || resp.Status == 501 {
		return fmt.Errorf("second-user implicit failure calendar returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	}
	if resp.Status != 201 {
		return fmt.Errorf("second-user implicit failure MKCALENDAR returned HTTP %d", resp.Status)
	}
	components, componentsPresent, err := strictImplicitFailureComponents(ctx, t.Client2, calendar)
	if err != nil {
		return err
	}
	media, err := strictImplicitFailureMediaTypes(ctx, t.Client2, calendar)
	if err != nil {
		return err
	}
	probes := []strictImplicitFailureProbe{
		{name: "method", precondition: "valid-calendar-object-resource", method: true},
		{name: "malformed", precondition: "valid-calendar-data", malformed: true},
	}
	if componentsPresent && !components["VTODO"] {
		probes = append(probes, strictImplicitFailureProbe{name: "unsupported-component", precondition: "supported-calendar-component", component: "VTODO"})
	} else {
		t.Notef("19e.17a unsupported-component variants skipped: VTODO is accepted or the component property is absent")
	}
	unsupportedData := strictImplicitFailureProbe{name: "unsupported-data", precondition: "supported-calendar-data"}
	if !strictCalendarMediaSupported(media, strictCalendarDataMediaType, "2.0") {
		unsupportedData.contentType = strictCalendarDataMediaType
	} else if !strictCalendarMediaSupported(media, "text/calendar", "9.9") {
		unsupportedData.contentType = "text/calendar; version=9.9"
		unsupportedData.version = "9.9"
	} else {
		t.Notef("19e.17a unsupported-data variants skipped: candidate media types are advertised")
	}
	if unsupportedData.contentType != "" {
		probes = append(probes, unsupportedData)
	}
	probes = append(probes, strictImplicitFailureProbe{name: "uid-conflict", precondition: "no-uid-conflict", changeUID: true})
	for _, probe := range probes {
		for _, overwrite := range []bool{false, true} {
			if err := strictImplicitFailureRunProbe(ctx, t, endpoints, calendar, organizer, attendee, probe, overwrite); err != nil {
				return err
			}
		}
	}
	return nil
}

func registerStrictImplicitFailures(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-implicit-failures",
		Cases: []harness.Case{
			{
				ID: "19e.17a-implicit-scheduling-failures", Group: "strict-implicit-failures", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictImplicitFailureRequired,
				Run: strictImplicitFailureRun,
			},
		},
	})
}
