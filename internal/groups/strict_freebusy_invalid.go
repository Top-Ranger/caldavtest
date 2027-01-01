package groups

import (
	"context"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictFreeBusyClassification struct {
	status       int
	precondition string
}

type strictFreeBusyProbe struct {
	name         string
	status       int
	precondition string
	mutate       func([]byte) ([]byte, error)
}

func strictFreeBusyValues(body []byte, component, name string) []string {
	values, err := strictAllowedChangePropertyValues(body, strictAllowedChangeTarget{component: component}, name)
	if err != nil {
		return nil
	}
	for i := range values {
		values[i] = strings.TrimSpace(values[i])
	}
	return values
}

func strictFreeBusyClassify(body []byte, outboxOrganizer string) strictFreeBusyClassification {
	return strictFreeBusyClassifyAddresses(body, []string{outboxOrganizer})
}

func strictFreeBusyClassifyAddresses(body []byte, outboxOrganizers []string) strictFreeBusyClassification {
	invalid := strictFreeBusyClassification{status: 400, precondition: "valid-scheduling-message"}
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(strings.TrimSpace(methods[0].Value), "REQUEST") {
		return invalid
	}
	freeBusyComponents := 0
	for _, component := range strictSchedulingMatrixComponents(body) {
		switch strings.ToUpper(strings.TrimSpace(component)) {
		case "VFREEBUSY":
			freeBusyComponents++
		case "VEVENT", "VTODO", "VJOURNAL", "VTIMEZONE":
			return invalid
		}
	}
	if freeBusyComponents != 1 {
		return invalid
	}
	for _, frame := range strictAllowedChangeFrames(ical.Unfold(string(body))) {
		if frame.name == "VALARM" {
			return invalid
		}
	}
	for _, name := range []string{"UID", "DTSTAMP", "DTSTART", "DTEND", "ORGANIZER"} {
		if len(strictFreeBusyValues(body, "VFREEBUSY", name)) != 1 {
			return invalid
		}
	}
	if len(strictFreeBusyValues(body, "VFREEBUSY", "ATTENDEE")) == 0 {
		return invalid
	}
	if len(strictFreeBusyValues(body, "VFREEBUSY", "CONTACT")) > 1 {
		return invalid
	}
	for _, name := range []string{"FREEBUSY", "DURATION", "REQUEST-STATUS", "URL"} {
		if len(strictFreeBusyValues(body, "VFREEBUSY", name)) != 0 {
			return invalid
		}
	}
	for _, name := range []string{"DTSTART", "DTEND"} {
		values := strictFreeBusyValues(body, "VFREEBUSY", name)
		if len(values) != 1 {
			return invalid
		}
		if _, err := time.Parse("20060102T150405Z", values[0]); err != nil {
			return invalid
		}
	}
	organizers := strictFreeBusyValues(body, "VFREEBUSY", "ORGANIZER")
	matches := false
	for _, candidate := range outboxOrganizers {
		if len(organizers) == 1 && strings.EqualFold(organizers[0], strings.TrimSpace(candidate)) {
			matches = true
			break
		}
	}
	if len(organizers) == 1 && !matches {
		return strictFreeBusyClassification{status: 403, precondition: "valid-organizer"}
	}
	return strictFreeBusyClassification{status: 200}
}

func strictFreeBusyLexical(body []byte, variant int) []byte {
	lines := ical.Unfold(string(body))
	for len(lines) != 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if variant%2 != 0 {
		for i := 0; i+1 < len(lines); i++ {
			first := strings.ToUpper(strings.TrimSpace(lines[i]))
			second := strings.ToUpper(strings.TrimSpace(lines[i+1]))
			if strings.HasPrefix(first, "BEGIN:") || strings.HasPrefix(first, "END:") || strings.HasPrefix(second, "BEGIN:") || strings.HasPrefix(second, "END:") {
				continue
			}
			lines[i], lines[i+1] = lines[i+1], lines[i]
		}
	}
	limit := 75
	if variant%2 != 0 {
		limit = 55
	}
	var folded []string
	for _, line := range lines {
		folded = append(folded, strictPayloadFoldLine(line, limit, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictFreeBusyRequestBody(uid, organizer, attendee string) []byte {
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//EN",
		"METHOD:REQUEST",
		"BEGIN:VFREEBUSY",
		"UID:" + uid,
		"DTSTAMP:20260202T000000Z",
		"DTSTART:20260202T000000Z",
		"DTEND:20260203T000000Z",
		"ORGANIZER:" + organizer,
		"ATTENDEE:" + attendee,
		"END:VFREEBUSY",
		"END:VCALENDAR",
	}
	return []byte(strings.Join(lines, "\r\n") + "\r\n")
}

func strictFreeBusyEdit(body []byte, component, name, operation, value string) ([]byte, error) {
	return strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: component}, name, operation, value)
}

func strictFreeBusyDuplicate(body []byte, component, name, value string) ([]byte, error) {
	if value == "" {
		values := strictFreeBusyValues(body, component, name)
		if len(values) != 1 {
			return nil, fmt.Errorf("%s has %d values, want one to duplicate", name, len(values))
		}
		value = values[0]
	}
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: component})
	if !found {
		return nil, fmt.Errorf("component %s not found", component)
	}
	lines = append(lines, "")
	copy(lines[frame.end+1:], lines[frame.end:])
	lines[frame.end] = name + ":" + value
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictFreeBusyDuplicateComponent(body []byte, component string) ([]byte, error) {
	lines := ical.Unfold(string(body))
	frame, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: component})
	if !found {
		return nil, fmt.Errorf("component %s not found", component)
	}
	root, found := strictAllowedChangeFindFrame(lines, strictAllowedChangeTarget{component: "VCALENDAR"})
	if !found {
		return nil, fmt.Errorf("VCALENDAR not found")
	}
	componentLines := append([]string{}, lines[frame.start:frame.end+1]...)
	updated := append([]string{}, lines[:root.end]...)
	updated = append(updated, componentLines...)
	updated = append(updated, lines[root.end:]...)
	return []byte(strings.Join(updated, "\r\n")), nil
}

func strictFreeBusyPropertyProbe(name, component, property, operation, value string) strictFreeBusyProbe {
	return strictFreeBusyProbe{name: name, status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
		if operation == "duplicate" {
			return strictFreeBusyDuplicate(body, component, property, value)
		}
		return strictFreeBusyEdit(body, component, property, operation, value)
	}}
}

func strictFreeBusyProbes() []strictFreeBusyProbe {
	probes := []strictFreeBusyProbe{
		strictFreeBusyPropertyProbe("missing METHOD", "VCALENDAR", "METHOD", "remove", ""),
		strictFreeBusyPropertyProbe("duplicate METHOD", "VCALENDAR", "METHOD", "duplicate", ""),
		strictFreeBusyPropertyProbe("wrong METHOD", "VCALENDAR", "METHOD", "modify", "CANCEL"),
		{name: "wrong component", status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
			text := strings.ReplaceAll(string(body), "BEGIN:VFREEBUSY", "BEGIN:VEVENT")
			text = strings.ReplaceAll(text, "END:VFREEBUSY", "END:VEVENT")
			return []byte(text), nil
		}},
		{name: "multiple VFREEBUSY", status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
			return strictFreeBusyDuplicateComponent(body, "VFREEBUSY")
		}},
		{name: "mixed VEVENT", status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
			return strictAllowedChangeInsertComponent(body, strictAllowedChangeTarget{component: "VCALENDAR"}, strictAllowedChangeTarget{component: "VEVENT"}, []string{"BEGIN:VEVENT", "UID:other-freebusy@caldavtest.local", "DTSTAMP:20260202T000000Z", "DTSTART:20260202T090000Z", "DTEND:20260202T100000Z", "SUMMARY:Other", "END:VEVENT"})
		}},
		strictFreeBusyPropertyProbe("missing UID", "VFREEBUSY", "UID", "remove", ""),
		strictFreeBusyPropertyProbe("duplicate UID", "VFREEBUSY", "UID", "duplicate", ""),
		strictFreeBusyPropertyProbe("missing DTSTAMP", "VFREEBUSY", "DTSTAMP", "remove", ""),
		strictFreeBusyPropertyProbe("duplicate DTSTAMP", "VFREEBUSY", "DTSTAMP", "duplicate", ""),
		strictFreeBusyPropertyProbe("missing DTSTART", "VFREEBUSY", "DTSTART", "remove", ""),
		strictFreeBusyPropertyProbe("duplicate DTSTART", "VFREEBUSY", "DTSTART", "duplicate", ""),
		strictFreeBusyPropertyProbe("floating DTSTART", "VFREEBUSY", "DTSTART", "modify", "20260202T000000"),
		{name: "timezone DTSTART", status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
			updated, err := strictFreeBusyEdit(body, "VFREEBUSY", "DTSTART", "modify", "20260202T000000")
			if err != nil {
				return nil, err
			}
			return strictForceSendSetParameter(updated, "DTSTART", "20260202T000000", "TZID", "America/New_York")
		}},
		strictFreeBusyPropertyProbe("missing DTEND", "VFREEBUSY", "DTEND", "remove", ""),
		strictFreeBusyPropertyProbe("duplicate DTEND", "VFREEBUSY", "DTEND", "duplicate", ""),
		strictFreeBusyPropertyProbe("floating DTEND", "VFREEBUSY", "DTEND", "modify", "20260203T000000"),
		strictFreeBusyPropertyProbe("DATE DTEND", "VFREEBUSY", "DTEND", "modify", "20260203"),
		strictFreeBusyPropertyProbe("missing ORGANIZER", "VFREEBUSY", "ORGANIZER", "remove", ""),
		strictFreeBusyPropertyProbe("duplicate ORGANIZER", "VFREEBUSY", "ORGANIZER", "duplicate", ""),
		strictFreeBusyPropertyProbe("missing ATTENDEE", "VFREEBUSY", "ATTENDEE", "remove", ""),
		strictFreeBusyPropertyProbe("forbidden FREEBUSY", "VFREEBUSY", "FREEBUSY", "add", "20260202T090000Z/20260202T100000Z"),
		strictFreeBusyPropertyProbe("forbidden DURATION", "VFREEBUSY", "DURATION", "add", "PT1H"),
		strictFreeBusyPropertyProbe("forbidden REQUEST-STATUS", "VFREEBUSY", "REQUEST-STATUS", "add", "2.0;Success"),
		strictFreeBusyPropertyProbe("forbidden URL", "VFREEBUSY", "URL", "add", "https://example.test/freebusy.ics"),
		{name: "duplicate CONTACT", status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
			updated, err := strictFreeBusyEdit(body, "VFREEBUSY", "CONTACT", "add", "mailto:contacts@example.test")
			if err != nil {
				return nil, err
			}
			return strictFreeBusyDuplicate(updated, "VFREEBUSY", "CONTACT", "")
		}},
		{name: "forbidden VALARM", status: 400, precondition: "valid-scheduling-message", mutate: func(body []byte) ([]byte, error) {
			return strictAllowedChangeInsertComponent(body, strictAllowedChangeTarget{component: "VFREEBUSY"}, strictAllowedChangeTarget{component: "VALARM"}, []string{"BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:Reminder", "TRIGGER:-PT15M", "END:VALARM"})
		}},
	}
	wrongOrganizer := strictFreeBusyPropertyProbe("wrong ORGANIZER", "VFREEBUSY", "ORGANIZER", "modify", "mailto:other@example.test")
	wrongOrganizer.status = 403
	wrongOrganizer.precondition = "valid-organizer"
	probes = append(probes, wrongOrganizer)
	return probes
}

func strictFreeBusyPost(ctx context.Context, t *harness.T, body []byte) (*client.Response, error) {
	return t.Fixtures.Request(ctx, "POST", strings.TrimPrefix(t.Feats.ScheduleOutboxURL, "/"), body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
}

func strictFreeBusyVerifyControl(t *harness.T, label string, resp *client.Response, uid, organizer, attendee string) bool {
	valid := strictExpectStatus(t, label, resp, 200)
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed schedule-response: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != caldavNamespace || root.Name.Local != "schedule-response" {
		t.Errorf("%s: root is not CALDAV:schedule-response", label)
		return false
	}
	responses := strictXMLChildren(root, caldavNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s: response count = %d, want one", label, len(responses))
		return false
	}
	response := responses[0]
	recipients := strictXMLChildren(response, caldavNamespace, "recipient")
	statuses := strictXMLChildren(response, caldavNamespace, "request-status")
	data := strictXMLChildren(response, caldavNamespace, "calendar-data")
	if len(recipients) != 1 || len(statuses) != 1 || len(data) != 1 {
		t.Errorf("%s: recipient/request-status/calendar-data counts = %d/%d/%d, want 1/1/1", label, len(recipients), len(statuses), len(data))
		valid = false
	}
	if len(recipients) == 1 {
		hrefs := strictXMLChildren(recipients[0], davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) != attendee {
			t.Errorf("%s: recipient hrefs = %+v, want %s", label, hrefs, attendee)
			valid = false
		}
	}
	if len(statuses) == 1 {
		class, ok := strictITIPStatusClass(strings.TrimSpace(strictXMLText(statuses[0])))
		if !ok || class != '2' {
			t.Errorf("%s: request-status = %q, want success", label, strictXMLText(statuses[0]))
			valid = false
		}
	}
	if len(data) != 1 {
		return valid
	}
	body := []byte(strictXMLText(data[0]))
	return strictFreeBusyVerifyReplyBody(t, label, body, uid, organizer, attendee) && valid
}

func strictFreeBusyVerifyReplyBody(t *harness.T, label string, body []byte, uid, organizer, attendee string) bool {
	valid := strictSchedulingMatrixComponentShape(t, label+" calendar-data", body, "VFREEBUSY", true)
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(strings.TrimSpace(methods[0].Value), "REPLY") {
		t.Errorf("%s: METHOD values = %+v, want REPLY", label, methods)
		valid = false
	}
	versions := strictSchedulingMatrixTopLevelProperties(body, "VERSION")
	if len(versions) != 1 || strings.TrimSpace(versions[0].Value) != "2.0" {
		t.Errorf("%s: VERSION values = %+v, want 2.0", label, versions)
		valid = false
	}
	prodids := strictSchedulingMatrixTopLevelProperties(body, "PRODID")
	if len(prodids) != 1 || strings.TrimSpace(prodids[0].Value) == "" {
		t.Errorf("%s: PRODID values = %+v, want one nonempty value", label, prodids)
		valid = false
	}
	for _, property := range []struct {
		name  string
		value string
	}{{"UID", uid}, {"DTSTART", "20260202T000000Z"}, {"DTEND", "20260203T000000Z"}, {"ORGANIZER", organizer}, {"ATTENDEE", attendee}} {
		values := strictSchedulingMatrixProperties(body, "VFREEBUSY", property.name)
		if len(values) != 1 || strings.TrimSpace(values[0].Value) != property.value {
			t.Errorf("%s: %s values = %+v, want %s", label, property.name, values, property.value)
			valid = false
		}
	}
	stamps := strictSchedulingMatrixProperties(body, "VFREEBUSY", "DTSTAMP")
	if len(stamps) != 1 {
		t.Errorf("%s: DTSTAMP count = %d, want one", label, len(stamps))
		valid = false
	} else if _, ok := strictSchedulingMatrixUTC(t, label+" DTSTAMP", stamps[0].Value); !ok {
		valid = false
	}
	if sequences := strictSchedulingMatrixProperties(body, "VFREEBUSY", "SEQUENCE"); len(sequences) != 0 {
		t.Errorf("%s: REPLY contains forbidden SEQUENCE", label)
		valid = false
	}
	for _, property := range append(append([]strictICalProperty{}, strictSchedulingMatrixProperties(body, "VFREEBUSY", "ORGANIZER")...), strictSchedulingMatrixProperties(body, "VFREEBUSY", "ATTENDEE")...) {
		for _, name := range []string{"SCHEDULE-AGENT", "SCHEDULE-STATUS"} {
			if _, exists := property.Parameters[name]; exists {
				t.Errorf("%s: generated property retains %s", label, name)
				valid = false
			}
		}
	}
	queryStart, _ := time.Parse("20060102T150405Z", "20260202T000000Z")
	queryEnd, _ := time.Parse("20060102T150405Z", "20260203T000000Z")
	for _, property := range strictSchedulingMatrixProperties(body, "VFREEBUSY", "FREEBUSY") {
		for _, encoded := range strictICalSplitUnquoted(property.Value, ',') {
			startValue, endValue, found := strings.Cut(strings.TrimSpace(encoded), "/")
			if !found {
				t.Errorf("%s: invalid FREEBUSY period %q", label, encoded)
				valid = false
				continue
			}
			start, startOK := strictSchedulingMatrixUTC(t, label+" FREEBUSY start", startValue)
			end, endOK := strictSchedulingMatrixUTC(t, label+" FREEBUSY end", endValue)
			if !startOK || !endOK {
				valid = false
				continue
			}
			if !start.Before(end) || start.Before(queryStart) || end.After(queryEnd) {
				t.Errorf("%s: FREEBUSY period %q is outside the request or has invalid chronology", label, encoded)
				valid = false
			}
		}
	}
	return valid
}

func strictFreeBusyControlState(t *harness.T, label string, endpoints *strictImplicitFailureEndpoints, before, after strictImplicitFailureState) bool {
	valid := true
	for _, check := range []struct {
		label   string
		changes strictForceSendChanges
	}{
		{label: "organizer calendar", changes: strictImplicitFailureDiff(t, endpoints.organizer, before.organizer.calendar, after.organizer.calendar)},
		{label: "recipient calendar", changes: strictImplicitFailureDiff(t, endpoints.recipient, before.recipient.calendar, after.recipient.calendar)},
	} {
		if !strictImplicitFailureNoChanges(t, label+" "+check.label, check.changes) {
			valid = false
		}
	}
	strictImplicitFailureDiff(t, endpoints.organizer, before.organizer.inbox, after.organizer.inbox)
	strictImplicitFailureDiff(t, endpoints.recipient, before.recipient.inbox, after.recipient.inbox)
	return valid
}

func strictFreeBusyRunProbe(ctx context.Context, t *harness.T, endpoints *strictImplicitFailureEndpoints, organizer string, probe strictFreeBusyProbe, body []byte) error {
	classification := strictFreeBusyClassify(body, organizer)
	if classification.status != probe.status || classification.precondition != probe.precondition {
		return fmt.Errorf("%s classifier returned %+v, want %d %s", probe.name, classification, probe.status, probe.precondition)
	}
	before, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	resp, err := strictFreeBusyPost(ctx, t, body)
	if err != nil {
		return err
	}
	after, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	label := "19e.17b " + probe.name
	strictImplicitFailureExpectUnchanged(t, label, endpoints, before, after)
	strictExpectError(t, label+" rejection", resp, probe.status, caldavNamespace, probe.precondition)
	return nil
}

func strictFreeBusyInvalidRun(ctx context.Context, t *harness.T) error {
	organizer := t.Feats.CalendarUserAddresses[0]
	recipient, err := user2Mailto(ctx, t)
	if err != nil {
		return err
	}
	if recipient == "" {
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
		organizer: &strictAgentEndpoint{client: t.Client, inbox: t.Feats.ScheduleInboxURL},
		recipient: &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true, trackSecond: trackSecond},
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
					t.Errorf("second-user free-busy cleanup %s: %v", secondObjects[i], err)
				}
			}
		}
		cleanupFirst := func() {
			created := t.Fixtures.Created()
			for i := len(created) - 1; i >= 0; i-- {
				if err := strictImplicitFailureDelete(cleanupCtx, t.Client, created[i]); err != nil {
					t.Errorf("first-user free-busy cleanup %s: %v", created[i], err)
				}
			}
		}
		cleanupSecond()
		cleanupFirst()
		residual, residualErr := strictImplicitFailureSnapshot(cleanupCtx, t, endpoints)
		if residualErr != nil {
			t.Errorf("free-busy residual snapshot: %v", residualErr)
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
			t.Errorf("free-busy final snapshot: %v", finalErr)
		} else {
			strictImplicitFailureExpectUnchanged(t, "19e.17b cleanup", endpoints, initial, final)
		}
	}()
	uid := fmt.Sprintf("strict-freebusy-invalid-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	controlBody := strictFreeBusyLexical(strictFreeBusyRequestBody(uid, organizer, recipient), 1)
	controlBefore, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	resp, err := strictFreeBusyPost(ctx, t, controlBody)
	if err != nil {
		return err
	}
	controlAfter, err := strictImplicitFailureSnapshot(ctx, t, endpoints)
	if err != nil {
		return err
	}
	strictFreeBusyControlState(t, "19e.17b valid control", endpoints, controlBefore, controlAfter)
	if resp.Status != 200 {
		if resp.Status == 403 {
			validOrganizer, xmlErr := strictHasXMLElement(resp.Body, caldavNamespace, "valid-organizer")
			if xmlErr == nil && validOrganizer {
				t.Errorf("19e.17b valid control organizer was rejected")
				return fmt.Errorf("valid control returned valid-organizer")
			}
		}
		if resp.Status == 403 || resp.Status == 404 || resp.Status == 405 || resp.Status == 501 {
			return fmt.Errorf("free-busy POST returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
		}
		t.Errorf("19e.17b valid control returned HTTP %d, want 200", resp.Status)
		return fmt.Errorf("valid free-busy control failed with HTTP %d", resp.Status)
	}
	if !strictFreeBusyVerifyControl(t, "19e.17b valid control", resp, uid, organizer, recipient) {
		return fmt.Errorf("valid free-busy control response is invalid")
	}
	probes := strictFreeBusyProbes()
	for i, probe := range probes {
		base := strictFreeBusyRequestBody(fmt.Sprintf("%s-%02d", uid, i), organizer, recipient)
		mutated, err := probe.mutate(base)
		if err != nil {
			return fmt.Errorf("%s fixture: %w", probe.name, err)
		}
		body := strictFreeBusyLexical(mutated, i%2)
		if err := strictFreeBusyRunProbe(ctx, t, endpoints, organizer, probe, body); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictFreeBusyInvalid(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-freebusy-invalid",
		Cases: []harness.Case{
			{
				ID: "19e.17b-freebusy-invalid-post", Group: "strict-freebusy-invalid", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingMatrixRequired,
				Run: strictSchedulingDeliveryCase("19e.17b", strictFreeBusyInvalidRun),
			},
		},
	})
}
