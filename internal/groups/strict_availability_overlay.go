package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictAvailabilityOverlayDocument struct {
	name string
	kind string
	body []byte
}

type strictAvailabilityOverlayQuery struct {
	name  string
	start string
	end   string
	want  []strictAvailabilityPeriod
}

type strictAvailabilityOverlaySecondFixture struct {
	home      string
	calendar  string
	documents []strictAvailabilityOverlayDocument
	paths     []string
	tracked   []string
}

type strictAvailabilityOverlayProperty struct {
	inbox    string
	original string
	present  bool
	dirty    bool
}

type strictAvailabilityOverlaySecond struct {
	recipient string
	home      string
	inbox     string
	organizer string
}

func strictAvailabilityOverlayITIPRequired(f *discovery.Features) bool {
	return strictAvailabilityRequired(f) && f.Requires("calendar-auto-schedule") && f.HasSecondUser && f.ScheduleOutboxURL != "" && len(f.CalendarUserAddresses) > 0
}

func strictAvailabilityOverlayEvent(uid, start, end, transparency string) []byte {
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "BEGIN:VEVENT", "UID:" + uid, "DTSTAMP:20260101T000000Z", "DTSTART:" + start, "DTEND:" + end}
	if transparency != "" {
		lines = append(lines, "TRANSP:"+transparency)
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	return ical.Serialize(lines)
}

func strictAvailabilityOverlayDocuments(prefix string, includeAvailability bool) []strictAvailabilityOverlayDocument {
	uid := func(name string) string { return prefix + "-" + name + "@caldavtest.local" }
	documents := make([]strictAvailabilityOverlayDocument, 0, 5)
	if includeAvailability {
		body := ical.Serialize([]string{
			"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN",
			"BEGIN:VAVAILABILITY", "UID:" + uid("availability"), "DTSTAMP:20260101T000000Z",
			"DTSTART:20260202T000000Z", "DTEND:20260202T230000Z", "BUSYTYPE:BUSY-UNAVAILABLE",
			"BEGIN:AVAILABLE", "UID:" + uid("available"), "DTSTAMP:20260101T000000Z",
			"DTSTART:20260202T080000Z", "DTEND:20260202T180000Z", "END:AVAILABLE",
			"END:VAVAILABILITY", "END:VCALENDAR",
		})
		documents = append(documents, strictAvailabilityOverlayDocument{name: "availability", kind: "availability", body: body})
	}
	documents = append(documents,
		strictAvailabilityOverlayDocument{name: "event-busy", kind: "event", body: strictAvailabilityOverlayEvent(uid("event-busy"), "20260202T120000Z", "20260202T140000Z", "")},
		strictAvailabilityOverlayDocument{name: "event-transparent", kind: "event", body: strictAvailabilityOverlayEvent(uid("event-transparent"), "20260202T100000Z", "20260202T110000Z", "TRANSPARENT")},
		strictAvailabilityOverlayDocument{name: "event-outside", kind: "event", body: strictAvailabilityOverlayEvent(uid("event-outside"), "20260202T233000Z", "20260202T234500Z", "OPAQUE")},
		strictAvailabilityOverlayDocument{name: "freebusy", kind: "freebusy", body: ical.Serialize([]string{
			"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN",
			"BEGIN:VFREEBUSY", "UID:" + uid("freebusy"), "DTSTAMP:20260101T000000Z",
			"DTSTART:20260202T000000Z", "DTEND:20260203T000000Z",
			"FREEBUSY;FBTYPE=BUSY-TENTATIVE:20260202T150000Z/20260202T160000Z",
			"FREEBUSY:20260202T170000Z/20260202T173000Z",
			"FREEBUSY;FBTYPE=FREE:20260202T103000Z/20260202T113000Z",
			"FREEBUSY;FBTYPE=BUSY-UNAVAILABLE:20260202T230000Z/20260202T231500Z",
			"END:VFREEBUSY", "END:VCALENDAR",
		})},
	)
	return documents
}

func strictAvailabilityOverlayQueries() []strictAvailabilityOverlayQuery {
	return []strictAvailabilityOverlayQuery{
		{name: "full", start: "20260202T000000Z", end: "20260203T000000Z", want: strictAvailabilityRangePeriods(
			"20260202T000000Z", "20260202T080000Z", "BUSY-UNAVAILABLE",
			"20260202T120000Z", "20260202T140000Z", "BUSY",
			"20260202T150000Z", "20260202T160000Z", "BUSY-TENTATIVE",
			"20260202T170000Z", "20260202T173000Z", "BUSY",
			"20260202T180000Z", "20260202T231500Z", "BUSY-UNAVAILABLE",
			"20260202T233000Z", "20260202T234500Z", "BUSY",
		)},
		{name: "clipped", start: "20260202T123000Z", end: "20260202T153000Z", want: strictAvailabilityRangePeriods(
			"20260202T123000Z", "20260202T140000Z", "BUSY",
			"20260202T150000Z", "20260202T153000Z", "BUSY-TENTATIVE",
		)},
	}
}

func strictAvailabilityOverlayValidateDocument(document strictAvailabilityOverlayDocument) error {
	if document.kind == "availability" {
		return strictAvailabilityValidateDocument(document.body, 1)
	}
	root, err := strictAvailabilityParseComponent(document.body)
	if err != nil {
		return err
	}
	if err := strictAvailabilityCheckProperties(root, []string{"VERSION", "PRODID"}, []string{"CALSCALE", "METHOD"}); err != nil {
		return err
	}
	if len(strictAvailabilityProperties(root, "METHOD")) != 0 {
		return fmt.Errorf("stored overlay object contains METHOD")
	}
	if values := strictAvailabilityProperties(root, "VERSION"); strings.TrimSpace(values[0].value) != "2.0" {
		return fmt.Errorf("stored overlay VERSION = %q, want 2.0", values[0].value)
	}
	if len(root.children) != 1 {
		return fmt.Errorf("stored overlay object has %d components, want one", len(root.children))
	}
	component := root.children[0]
	wantName := "VEVENT"
	if document.kind == "freebusy" {
		wantName = "VFREEBUSY"
	}
	if component.name != wantName {
		return fmt.Errorf("stored overlay component = %s, want %s", component.name, wantName)
	}
	optional := []string{"TRANSP"}
	if document.kind == "freebusy" {
		optional = nil
	}
	if err := strictAvailabilityCheckProperties(component, []string{"UID", "DTSTAMP", "DTSTART", "DTEND"}, optional); err != nil {
		return err
	}
	if _, err := strictAvailabilityParseTime(strictAvailabilityProperties(component, "DTSTAMP")[0].value); err != nil {
		return fmt.Errorf("invalid stored overlay DTSTAMP: %w", err)
	}
	start, err := strictAvailabilityParseTime(strictAvailabilityProperties(component, "DTSTART")[0].value)
	if err != nil {
		return err
	}
	end, err := strictAvailabilityParseTime(strictAvailabilityProperties(component, "DTEND")[0].value)
	if err != nil || !end.After(start) {
		return fmt.Errorf("stored overlay component has invalid chronology")
	}
	if len(component.children) != 0 {
		return fmt.Errorf("stored overlay component contains nested components")
	}
	if document.kind == "event" {
		for _, property := range strictAvailabilityProperties(component, "TRANSP") {
			value := strings.ToUpper(strings.TrimSpace(property.value))
			if value != "OPAQUE" && value != "TRANSPARENT" {
				return fmt.Errorf("invalid VEVENT TRANSP %q", property.value)
			}
		}
		return nil
	}
	if len(strictAvailabilityProperties(component, "FREEBUSY")) == 0 {
		return fmt.Errorf("stored VFREEBUSY has no FREEBUSY property")
	}
	periods, err := strictAvailabilityPeriods(document.body)
	if err != nil {
		return err
	}
	if len(periods) == 0 {
		return fmt.Errorf("stored VFREEBUSY has no periods")
	}
	return nil
}

func strictAvailabilityOverlayPeriodsEqual(a, b []strictAvailabilityPeriod) bool {
	a = strictAvailabilityCanonicalPeriods(append([]strictAvailabilityPeriod(nil), a...))
	b = strictAvailabilityCanonicalPeriods(append([]strictAvailabilityPeriod(nil), b...))
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if !a[index].start.Equal(b[index].start) || !a[index].end.Equal(b[index].end) || a[index].kind != b[index].kind {
			return false
		}
	}
	return true
}

func strictAvailabilityOverlayRequireComponents(components map[string]bool, present bool, required []string, label string, t *harness.T) error {
	if !present {
		t.Errorf("%s supported-calendar-component-set is absent", label)
		return fmt.Errorf("%s component discovery is absent", label)
	}
	for _, name := range required {
		if !components[name] {
			t.Errorf("%s supported-calendar-component-set lacks %s", label, name)
			return fmt.Errorf("%s lacks %s", label, name)
		}
	}
	return nil
}

func strictAvailabilityOverlayStoreFirst(ctx context.Context, t *harness.T, calendar string, documents []strictAvailabilityOverlayDocument) error {
	for _, document := range documents {
		if err := strictAvailabilityOverlayValidateDocument(document); err != nil {
			return fmt.Errorf("19g.9c %s fixture: %w", document.name, err)
		}
		object := calendar + "/" + document.name + ".ics"
		label := "19g.9c " + document.name
		if err := strictAvailabilityPut(ctx, t, object, document.body, label); err != nil {
			return err
		}
		stored, err := strictAvailabilityGet(ctx, t, object, label)
		if err != nil {
			return err
		}
		if !strictAvailabilitySameDocument(document.body, stored) {
			t.Errorf("%s stored object differs", label)
			return fmt.Errorf("%s stored object differs", label)
		}
		if err := strictAvailabilityOverlayValidateDocument(strictAvailabilityOverlayDocument{name: document.name, kind: document.kind, body: stored}); err != nil {
			t.Errorf("%s stored object: %v", label, err)
			return err
		}
	}
	return nil
}

func strictAvailabilityOverlayReportRun(ctx context.Context, t *harness.T) error {
	required := []string{"VAVAILABILITY", "VEVENT", "VFREEBUSY"}
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-overlay-report", required...)
	if err != nil {
		return err
	}
	components, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if err := strictAvailabilityOverlayRequireComponents(components, present, required, "19g.9c REPORT", t); err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-overlay-%x", t.Fixtures.RNG().Uint64())
	if err := strictAvailabilityOverlayStoreFirst(ctx, t, calendar, strictAvailabilityOverlayDocuments(prefix, true)); err != nil {
		return err
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		if err := strictAvailabilityReport(ctx, t, calendar, query.start, query.end, "19g.9c REPORT "+query.name, query.want); err != nil {
			return err
		}
	}
	return nil
}

func (f *strictAvailabilityOverlaySecondFixture) cleanup(ctx context.Context, t *harness.T) {
	for index := len(f.tracked) - 1; index >= 0; index-- {
		candidate := f.tracked[index]
		response, err := strictAvailabilitySecondRequest(ctx, t, f.home, "DELETE", candidate, nil)
		if err != nil {
			t.Errorf("19g.9c cleanup DELETE %s: %v", candidate, err)
		} else if response.Status < 200 || response.Status >= 300 && response.Status != http.StatusNotFound {
			t.Errorf("19g.9c cleanup DELETE %s returned HTTP %d", candidate, response.Status)
		}
		if err := strictAvailabilitySecondAbsent(ctx, t, f.home, candidate); err != nil {
			t.Errorf("19g.9c cleanup verification %s: %v", candidate, err)
		}
	}
	f.tracked = nil
}

func strictAvailabilityOverlaySecondComponents(ctx context.Context, t *harness.T, home, calendar string, required []string) error {
	response, err := strictAvailabilitySecondRequest(ctx, t, home, "PROPFIND", calendar, dav.PropfindBody(false, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`))
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.9c second-user component PROPFIND", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19g.9c second-user component PROPFIND returned HTTP %d", response.Status)
		return fmt.Errorf("19g.9c second-user component PROPFIND returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return err
	}
	target := strictXMLResponse(root, calendar)
	if target == nil {
		t.Errorf("19g.9c second-user component PROPFIND omitted the calendar")
		return fmt.Errorf("19g.9c second-user component response is missing")
	}
	property := strictXMLProperty(target, caldavNamespace, "supported-calendar-component-set", 200)
	components := map[string]bool{}
	if property == nil {
		return strictAvailabilityOverlayRequireComponents(components, false, required, "19g.9c second-user", t)
	}
	present := true
	for _, component := range strictXMLChildren(property, caldavNamespace, "comp") {
		name := strings.ToUpper(strictXMLAttr(component, "", "name"))
		if name != "" {
			components[name] = true
		}
	}
	return strictAvailabilityOverlayRequireComponents(components, present, required, "19g.9c second-user", t)
}

func (f *strictAvailabilityOverlaySecondFixture) verifyStored(ctx context.Context, t *harness.T, label string) error {
	for index, document := range f.documents {
		response, err := strictAvailabilitySecondRequest(ctx, t, f.home, "GET", f.paths[index], nil)
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" "+document.name+" GET", response)
		if response.Status != http.StatusOK {
			t.Errorf("%s %s GET returned HTTP %d", label, document.name, response.Status)
			return fmt.Errorf("%s %s GET returned HTTP %d", label, document.name, response.Status)
		}
		if !strictAvailabilitySameDocument(document.body, response.Body) {
			t.Errorf("%s %s stored object differs", label, document.name)
			return fmt.Errorf("%s %s stored object differs", label, document.name)
		}
		stored := strictAvailabilityOverlayDocument{name: document.name, kind: document.kind, body: response.Body}
		if err := strictAvailabilityOverlayValidateDocument(stored); err != nil {
			t.Errorf("%s %s stored object: %v", label, document.name, err)
			return err
		}
	}
	return nil
}

func strictAvailabilityOverlayCreateSecondFixture(ctx context.Context, t *harness.T, home, name string, required []string, documents []strictAvailabilityOverlayDocument) (result *strictAvailabilityOverlaySecondFixture, err error) {
	fixture := &strictAvailabilityOverlaySecondFixture{home: home, documents: documents}
	defer func() {
		if err == nil {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		fixture.cleanup(cleanupCtx, t)
	}()
	candidate := fixtures.JoinPath(strictDefaultCalendarRequestPath(home), t.Fixtures.Path(name))
	calendar, err := strictAvailabilitySecondPath(t, home, candidate)
	if err != nil {
		return nil, err
	}
	if err := strictAvailabilitySecondAbsent(ctx, t, home, calendar); err != nil {
		t.Errorf("19g.9c %s calendar preflight: %v", name, err)
		return nil, err
	}
	fixture.tracked = append(fixture.tracked, calendar)
	response, err := strictAvailabilitySecondRequest(ctx, t, home, "MKCALENDAR", calendar, dav.MkcalendarBody("availability-overlay", required...))
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, "19g.9c "+name+" MKCALENDAR", response)
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusUnsupportedMediaType:
		return nil, fmt.Errorf("19g.9c %s MKCALENDAR returned HTTP %d: %w", name, response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusCreated {
		t.Errorf("19g.9c %s MKCALENDAR returned HTTP %d", name, response.Status)
		return nil, fmt.Errorf("19g.9c %s MKCALENDAR returned HTTP %d", name, response.Status)
	}
	fixture.calendar = calendar
	if err := strictAvailabilityOverlaySecondComponents(ctx, t, home, calendar, required); err != nil {
		return nil, err
	}
	for _, document := range documents {
		if err := strictAvailabilityOverlayValidateDocument(document); err != nil {
			return nil, fmt.Errorf("19g.9c %s fixture: %w", document.name, err)
		}
		object, pathErr := strictAvailabilitySecondPath(t, home, fixtures.JoinPath(calendar, document.name+".ics"))
		if pathErr != nil {
			return nil, pathErr
		}
		if err := strictAvailabilitySecondAbsent(ctx, t, home, object); err != nil {
			t.Errorf("19g.9c %s preflight: %v", document.name, err)
			return nil, err
		}
		fixture.tracked = append(fixture.tracked, object)
		response, err = strictAvailabilitySecondRequest(ctx, t, home, "PUT", object, document.body)
		if err != nil {
			return nil, err
		}
		strictNoteStatus(t, "19g.9c "+document.name+" PUT", response)
		switch response.Status {
		case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
			return nil, fmt.Errorf("19g.9c %s PUT returned HTTP %d: %w", document.name, response.Status, fixtures.ErrUnsupported)
		}
		if response.Status != http.StatusCreated {
			t.Errorf("19g.9c %s PUT returned HTTP %d", document.name, response.Status)
			return nil, fmt.Errorf("19g.9c %s PUT returned HTTP %d", document.name, response.Status)
		}
		fixture.paths = append(fixture.paths, object)
	}
	if err := fixture.verifyStored(ctx, t, "19g.9c initial read-back"); err != nil {
		return nil, err
	}
	return fixture, nil
}

func strictAvailabilityOverlaySecondReport(ctx context.Context, t *harness.T, fixture *strictAvailabilityOverlaySecondFixture, query strictAvailabilityOverlayQuery) ([]strictAvailabilityPeriod, error) {
	label := "19g.9c second-user REPORT " + query.name
	response, err := strictAvailabilitySecondRequest(ctx, t, fixture.home, "REPORT", fixture.calendar, dav.FreeBusyQueryBody(query.start, query.end))
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	root, err := strictAvailabilityParseComponent(response.Body)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return nil, err
	}
	if len(strictAvailabilityProperties(root, "METHOD")) != 0 {
		t.Errorf("%s contains METHOD", label)
		return nil, fmt.Errorf("%s contains METHOD", label)
	}
	if !strictAvailabilityExpectPeriods(t, label, response.Body, query.want) {
		return nil, fmt.Errorf("%s periods differ", label)
	}
	periods, err := strictAvailabilityPeriods(response.Body)
	if err != nil {
		return nil, err
	}
	return strictAvailabilityCanonicalPeriods(periods), nil
}

func strictAvailabilityOverlayRequestBody(uid, organizer, recipient string, query strictAvailabilityOverlayQuery) []byte {
	return ical.Serialize([]string{
		"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN", "METHOD:REQUEST",
		"BEGIN:VFREEBUSY", "UID:" + uid, "DTSTAMP:20260202T000000Z",
		"DTSTART:" + query.start, "DTEND:" + query.end,
		"ORGANIZER:" + organizer, "ATTENDEE:" + recipient,
		"END:VFREEBUSY", "END:VCALENDAR",
	})
}

func strictAvailabilityOverlayVerifyReply(t *harness.T, label string, body []byte, uid, organizer, recipient string, query strictAvailabilityOverlayQuery) bool {
	valid := strictSchedulingMatrixComponentShape(t, label, body, "VFREEBUSY", true)
	methods := strictSchedulingMatrixTopLevelProperties(body, "METHOD")
	if len(methods) != 1 || !strings.EqualFold(strings.TrimSpace(methods[0].Value), "REPLY") {
		t.Errorf("%s METHOD values = %+v, want REPLY", label, methods)
		valid = false
	}
	for _, property := range []struct {
		name  string
		value string
	}{{"UID", uid}, {"DTSTART", query.start}, {"DTEND", query.end}, {"ORGANIZER", organizer}, {"ATTENDEE", recipient}} {
		values := strictSchedulingMatrixProperties(body, "VFREEBUSY", property.name)
		if len(values) != 1 || strings.TrimSpace(values[0].Value) != property.value {
			t.Errorf("%s %s values = %+v, want %s", label, property.name, values, property.value)
			valid = false
		}
	}
	stamps := strictSchedulingMatrixProperties(body, "VFREEBUSY", "DTSTAMP")
	if len(stamps) != 1 {
		t.Errorf("%s DTSTAMP count = %d, want one", label, len(stamps))
		valid = false
	} else if _, ok := strictSchedulingMatrixUTC(t, label+" DTSTAMP", stamps[0].Value); !ok {
		valid = false
	}
	if sequences := strictSchedulingMatrixProperties(body, "VFREEBUSY", "SEQUENCE"); len(sequences) != 0 {
		t.Errorf("%s contains forbidden SEQUENCE", label)
		valid = false
	}
	for _, property := range append(append([]strictICalProperty{}, strictSchedulingMatrixProperties(body, "VFREEBUSY", "ORGANIZER")...), strictSchedulingMatrixProperties(body, "VFREEBUSY", "ATTENDEE")...) {
		for _, name := range []string{"SCHEDULE-AGENT", "SCHEDULE-STATUS"} {
			if _, exists := property.Parameters[name]; exists {
				t.Errorf("%s retains %s", label, name)
				valid = false
			}
		}
	}
	if !strictAvailabilityExpectPeriods(t, label, body, query.want) {
		valid = false
	}
	periods, err := strictAvailabilityPeriods(body)
	if err != nil {
		return false
	}
	queryStart, startErr := strictAvailabilityParseTime(query.start)
	queryEnd, endErr := strictAvailabilityParseTime(query.end)
	if startErr != nil || endErr != nil {
		return false
	}
	for _, period := range periods {
		if period.start.Before(queryStart) || period.end.After(queryEnd) {
			t.Errorf("%s period %+v is outside the request", label, period)
			valid = false
		}
	}
	return valid
}

func strictAvailabilityOverlayPost(ctx context.Context, t *harness.T, uid, organizer, recipient string, query strictAvailabilityOverlayQuery) ([]strictAvailabilityPeriod, error) {
	label := "19g.9c iTIP " + query.name
	request := strictAvailabilityOverlayRequestBody(uid, organizer, recipient, query)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "POST", strings.TrimPrefix(strictReportPath(t.Feats.ScheduleOutboxURL), "/"), request, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" POST", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s POST returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("%s POST returned HTTP %d", label, response.Status)
	}
	results := strictFreeBusyParseRecipientResults(t, label, response)
	var result strictFreeBusyRecipientResult
	found := false
	for href, candidate := range results {
		if href == recipient || strictSameHref(href, recipient) {
			if found {
				t.Errorf("%s recipient response is duplicated", label)
				return nil, fmt.Errorf("%s recipient response is duplicated", label)
			}
			result = candidate
			found = true
		}
	}
	if !found || len(results) != 1 || result.class != '2' || !result.hasData {
		t.Errorf("%s recipient response is missing successful calendar-data", label)
		return nil, fmt.Errorf("%s recipient response is invalid", label)
	}
	normalized, err := strictAvailabilityNormalizePeriods(result.data)
	if err != nil {
		t.Errorf("%s normalization: %v", label, err)
		return nil, err
	}
	if !strictAvailabilityOverlayVerifyReply(t, label+" reply", normalized, uid, organizer, recipient, query) {
		return nil, fmt.Errorf("%s reply is invalid", label)
	}
	periods, err := strictAvailabilityPeriods(normalized)
	if err != nil {
		return nil, err
	}
	return strictAvailabilityCanonicalPeriods(periods), nil
}

func strictAvailabilityOverlayReadProperty(ctx context.Context, t *harness.T, inbox string) (*strictAvailabilityOverlayProperty, error) {
	clean, err := strictAvailabilitySecondPath(t, "/", inbox)
	if err != nil {
		return nil, err
	}
	original, present, err := strictReadCalendarPropertyWithClient(ctx, t.Client2, clean, caldavNamespace, "calendar-availability")
	if err != nil {
		return nil, err
	}
	return &strictAvailabilityOverlayProperty{inbox: clean, original: original, present: present}, nil
}

func (p *strictAvailabilityOverlayProperty) write(ctx context.Context, t *harness.T, value *string, label string) (string, error) {
	var body []byte
	if value == nil {
		body = dav.PropPatchRemoveBody(`<C:calendar-availability xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	} else {
		body = dav.PropPatchSetBody(strictAvailabilityProperty(*value))
	}
	response, err := strictAvailabilitySecondRequest(ctx, t, "/", "PROPPATCH", p.inbox, body)
	if err != nil {
		return "", err
	}
	return strictAvailabilityPropertyPatch(t, label, p.inbox, response), nil
}

func (p *strictAvailabilityOverlayProperty) verify(ctx context.Context, t *harness.T, value string, present bool, label string) error {
	got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client2, p.inbox, caldavNamespace, "calendar-availability")
	if err != nil {
		return err
	}
	if found != present || present && !strictTimezoneSemanticEqual(got, value) {
		t.Errorf("%s property state differs: present=%v want=%v", label, found, present)
		return fmt.Errorf("%s property state differs", label)
	}
	return nil
}

func (p *strictAvailabilityOverlayProperty) restore(ctx context.Context, t *harness.T) error {
	if !p.dirty {
		return nil
	}
	var value *string
	if p.present {
		value = &p.original
	}
	outcome, err := p.write(ctx, t, value, "19g.9c restore calendar-availability")
	if err != nil {
		return err
	}
	if outcome != "success" {
		return fmt.Errorf("19g.9c property restoration returned %s", outcome)
	}
	if err := p.verify(ctx, t, p.original, p.present, "19g.9c restored property"); err != nil {
		return err
	}
	p.dirty = false
	return nil
}

func (p *strictAvailabilityOverlayProperty) restoreDeferred(t *harness.T) {
	if !p.dirty {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := p.restore(ctx, t); err != nil {
		t.Errorf("19g.9c deferred property restoration: %v", err)
	}
}

func strictAvailabilityOverlaySecondContext(ctx context.Context, t *harness.T) (*strictAvailabilityOverlaySecond, error) {
	if t.Client2 == nil || !t.Feats.HasSecondUser {
		return nil, fmt.Errorf("second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	recipient, home, err := strictAvailabilitySecondDiscovery(ctx, t)
	if err != nil {
		return nil, err
	}
	if recipient == "" || home == "" {
		return nil, fmt.Errorf("second-user address or home is missing: %w", fixtures.ErrUnsupported)
	}
	principal, err := strictAvailabilitySecondPrincipal(ctx, t)
	if err != nil {
		return nil, err
	}
	if principal == "" {
		return nil, fmt.Errorf("second-user principal is missing: %w", fixtures.ErrUnsupported)
	}
	principalPath, err := strictAvailabilitySecondPath(t, "/", principal)
	if err != nil {
		return nil, err
	}
	response, err := strictAvailabilitySecondRequest(ctx, t, principalPath, "PROPFIND", principalPath, dav.PropfindBody(false, `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`))
	if err != nil {
		return nil, err
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("second-user Inbox discovery returned HTTP %d", response.Status)
	}
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		return nil, err
	}
	inbox := ""
	for index := range multistatus.Responses {
		if property := multistatus.Responses[index].Prop(); property != nil && property.ScheduleInboxURL.Href != "" {
			inbox = strings.TrimSpace(property.ScheduleInboxURL.Href)
			break
		}
	}
	if inbox == "" {
		return nil, fmt.Errorf("second-user Inbox is missing: %w", fixtures.ErrUnsupported)
	}
	inbox, err = strictAvailabilitySecondPath(t, "/", inbox)
	if err != nil {
		return nil, err
	}
	return &strictAvailabilityOverlaySecond{recipient: recipient, home: home, inbox: inbox, organizer: t.Feats.CalendarUserAddresses[0]}, nil
}

func strictAvailabilityOverlayClearProperty(ctx context.Context, t *harness.T, property *strictAvailabilityOverlayProperty) error {
	if !property.present {
		return nil
	}
	property.dirty = true
	outcome, err := property.write(ctx, t, nil, "19g.9c clear calendar-availability")
	if err != nil {
		return err
	}
	if outcome == "protected" {
		if err := property.verify(ctx, t, property.original, true, "19g.9c protected original"); err != nil {
			return err
		}
		property.dirty = false
		return fmt.Errorf("calendar-availability is protected: %w", fixtures.ErrUnsupported)
	}
	if outcome != "success" {
		return fmt.Errorf("19g.9c property clear returned %s", outcome)
	}
	return property.verify(ctx, t, "", false, "19g.9c cleared property")
}

func strictAvailabilityOverlayITIPRun(ctx context.Context, t *harness.T) error {
	second, err := strictAvailabilityOverlaySecondContext(ctx, t)
	if err != nil {
		return err
	}
	property, err := strictAvailabilityOverlayReadProperty(ctx, t, second.inbox)
	if err != nil {
		return err
	}
	property.dirty = property.present
	defer property.restoreDeferred(t)
	if err := strictAvailabilityOverlayClearProperty(ctx, t, property); err != nil {
		return err
	}
	required := []string{"VAVAILABILITY", "VEVENT", "VFREEBUSY"}
	prefix := fmt.Sprintf("availability-overlay-itip-%x", t.Fixtures.RNG().Uint64())
	fixture, err := strictAvailabilityOverlayCreateSecondFixture(ctx, t, second.home, "strict-availability-overlay-itip", required, strictAvailabilityOverlayDocuments(prefix, true))
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		fixture.cleanup(cleanupCtx, t)
	}()
	for _, query := range strictAvailabilityOverlayQueries() {
		reported, err := strictAvailabilityOverlaySecondReport(ctx, t, fixture, query)
		if err != nil {
			return err
		}
		replied, err := strictAvailabilityOverlayPost(ctx, t, prefix+"-"+query.name, second.organizer, second.recipient, query)
		if err != nil {
			return err
		}
		if !strictAvailabilityOverlayPeriodsEqual(reported, replied) {
			t.Errorf("19g.9c %s REPORT and iTIP periods differ", query.name)
			return fmt.Errorf("19g.9c %s entry points differ", query.name)
		}
	}
	if err := fixture.verifyStored(ctx, t, "19g.9c post-iTIP read-back"); err != nil {
		return err
	}
	return property.verify(ctx, t, "", false, "19g.9c baseline property")
}

func strictAvailabilityOverlayInboxRun(ctx context.Context, t *harness.T) error {
	second, err := strictAvailabilityOverlaySecondContext(ctx, t)
	if err != nil {
		return err
	}
	property, err := strictAvailabilityOverlayReadProperty(ctx, t, second.inbox)
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-overlay-inbox-%x", t.Fixtures.RNG().Uint64())
	documents := strictAvailabilityOverlayDocuments(prefix, true)
	value := string(documents[0].body)
	property.dirty = true
	defer property.restoreDeferred(t)
	outcome, err := property.write(ctx, t, &value, "19g.9c set calendar-availability")
	if err != nil {
		return err
	}
	if outcome == "protected" {
		if err := property.verify(ctx, t, property.original, property.present, "19g.9c protected property"); err != nil {
			return err
		}
		property.dirty = false
		return fmt.Errorf("calendar-availability is protected: %w", fixtures.ErrUnsupported)
	}
	if outcome != "success" {
		return fmt.Errorf("19g.9c property set returned %s", outcome)
	}
	if err := property.verify(ctx, t, value, true, "19g.9c overlay property"); err != nil {
		return err
	}
	if err := strictAvailabilityValidateDocument([]byte(value), 1); err != nil {
		return err
	}
	required := []string{"VEVENT", "VFREEBUSY"}
	fixture, err := strictAvailabilityOverlayCreateSecondFixture(ctx, t, second.home, "strict-availability-overlay-inbox", required, documents[1:])
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		fixture.cleanup(cleanupCtx, t)
	}()
	for _, query := range strictAvailabilityOverlayQueries() {
		if _, err := strictAvailabilityOverlayPost(ctx, t, prefix+"-"+query.name, second.organizer, second.recipient, query); err != nil {
			return err
		}
	}
	if err := fixture.verifyStored(ctx, t, "19g.9c post-Inbox-iTIP read-back"); err != nil {
		return err
	}
	return property.verify(ctx, t, value, true, "19g.9c preserved overlay property")
}
