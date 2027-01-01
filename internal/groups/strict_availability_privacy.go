package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictAvailabilityPrivacyResponse struct {
	reply      bool
	uid        string
	organizer  string
	recipient  string
	query      strictAvailabilityOverlayQuery
	sourceUIDs []string
}

func strictAvailabilityPrivacyProperties() []string {
	return []string{"SUMMARY", "LOCATION", "DESCRIPTION", "ORGANIZER", "CONTACT", "URL", "CATEGORIES", "COMMENT", "CLASS", "X-CALDAVTEST-PRIVATE"}
}

func strictAvailabilityPrivacyProperty(name string, available bool) []string {
	suffix := "parent"
	if available {
		suffix = "available"
	}
	value := "Private " + strings.ToLower(name) + " " + suffix
	switch name {
	case "ORGANIZER", "CONTACT":
		value = "mailto:private-" + strings.ToLower(name) + "-" + suffix + "@example.invalid"
	case "URL":
		value = "https://example.invalid/private-" + suffix
	case "CLASS":
		value = "PRIVATE"
	}
	if available && name != "SUMMARY" && name != "LOCATION" && name != "DESCRIPTION" && name != "X-CALDAVTEST-PRIVATE" {
		return nil
	}
	return []string{name + ":" + value}
}

func strictAvailabilityPrivacyAvailability(prefix string, removed map[string]bool) []byte {
	body := string(strictAvailabilityOverlayDocuments(prefix, true)[0].body)
	var parent, available []string
	for _, name := range strictAvailabilityPrivacyProperties() {
		if removed[name] {
			continue
		}
		parent = append(parent, strictAvailabilityPrivacyProperty(name, false)...)
		available = append(available, strictAvailabilityPrivacyProperty(name, true)...)
	}
	if len(parent) != 0 {
		body = strings.Replace(body, "END:VAVAILABILITY", strings.Join(parent, "\r\n")+"\r\nEND:VAVAILABILITY", 1)
	}
	if len(available) != 0 {
		body = strings.Replace(body, "END:AVAILABLE", strings.Join(available, "\r\n")+"\r\nEND:AVAILABLE", 1)
	}
	return []byte(body)
}

func strictAvailabilityPrivacyInsert(body []byte, marker string, lines []string) []byte {
	return []byte(strings.Replace(string(body), marker, strings.Join(lines, "\r\n")+"\r\n"+marker, 1))
}

func strictAvailabilityPrivacyDocuments(prefix string) []strictAvailabilityOverlayDocument {
	documents := strictAvailabilityOverlayDocuments(prefix, true)
	documents[0].body = strictAvailabilityPrivacyAvailability(prefix, map[string]bool{})
	for index := 1; index < 4; index++ {
		documents[index].body = strictAvailabilityPrivacyInsert(documents[index].body, "END:VEVENT", []string{
			"SUMMARY:Private event summary " + documents[index].name,
			"LOCATION:Private event location " + documents[index].name,
			"DESCRIPTION:Private event description " + documents[index].name,
			"ORGANIZER:mailto:private-event-" + documents[index].name + "@example.invalid",
			"ATTENDEE:mailto:private-attendee-" + documents[index].name + "@example.invalid",
			"X-CALDAVTEST-EVENT:Private event extension " + documents[index].name,
		})
	}
	documents[4].body = strictAvailabilityPrivacyInsert(documents[4].body, "END:VFREEBUSY", []string{
		"CONTACT:mailto:private-freebusy-contact@example.invalid",
		"URL:https://example.invalid/private-freebusy",
		"COMMENT:Private freebusy comment",
		"X-CALDAVTEST-FREEBUSY:Private freebusy extension",
	})
	return documents
}

func strictAvailabilityPrivacySourceUIDs(documents []strictAvailabilityOverlayDocument) ([]string, error) {
	var result []string
	var walk func(*strictAvailabilityComponent) error
	walk = func(component *strictAvailabilityComponent) error {
		for _, property := range component.properties {
			if property.name == "UID" {
				value := strings.TrimSpace(property.value)
				if value == "" {
					return fmt.Errorf("empty source UID")
				}
				result = append(result, value)
			}
		}
		for _, child := range component.children {
			if err := walk(child); err != nil {
				return err
			}
		}
		return nil
	}
	for _, document := range documents {
		root, err := strictAvailabilityParseComponent(document.body)
		if err != nil {
			return nil, err
		}
		if err := walk(root); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func strictAvailabilityPrivacyCheckProperties(component *strictAvailabilityComponent, allowed, required []string) error {
	allowedSet := map[string]bool{}
	for _, name := range allowed {
		allowedSet[name] = true
	}
	counts := map[string]int{}
	for _, property := range component.properties {
		if !allowedSet[property.name] {
			return fmt.Errorf("generated %s contains nonessential property %s", component.name, property.name)
		}
		counts[property.name]++
		if property.name != "FREEBUSY" && len(property.parameters) != 0 {
			return fmt.Errorf("generated %s has parameters on %s", component.name, property.name)
		}
		if property.name == "FREEBUSY" {
			for name := range property.parameters {
				if name != "FBTYPE" {
					return fmt.Errorf("generated FREEBUSY has nonessential parameter %s", name)
				}
			}
		}
	}
	for _, name := range required {
		if counts[name] != 1 {
			return fmt.Errorf("generated %s has %d %s properties, want one", component.name, counts[name], name)
		}
	}
	return nil
}

func strictAvailabilityPrivacyPropertyValue(component *strictAvailabilityComponent, name string) string {
	values := strictAvailabilityProperties(component, name)
	if len(values) != 1 {
		return ""
	}
	return strings.TrimSpace(values[0].value)
}

func strictAvailabilityPrivacyValidateResponse(body []byte, options strictAvailabilityPrivacyResponse) error {
	upper := strings.ToUpper(string(body))
	for _, marker := range []string{"PRIVATE", "X-CALDAVTEST-"} {
		if strings.Contains(upper, marker) {
			return fmt.Errorf("generated free-busy response leaked marker %s", marker)
		}
	}
	root, err := strictAvailabilityParseComponent(body)
	if err != nil {
		return err
	}
	if root.name != "VCALENDAR" || len(root.children) != 1 || root.children[0].name != "VFREEBUSY" {
		return fmt.Errorf("generated response must contain exactly one VFREEBUSY and no other components")
	}
	rootAllowed := []string{"VERSION", "PRODID", "CALSCALE"}
	rootRequired := []string{"VERSION", "PRODID"}
	if options.reply {
		rootAllowed = append(rootAllowed, "METHOD")
		rootRequired = append(rootRequired, "METHOD")
	}
	if err := strictAvailabilityPrivacyCheckProperties(root, rootAllowed, rootRequired); err != nil {
		return err
	}
	if value := strictAvailabilityPrivacyPropertyValue(root, "VERSION"); value != "2.0" {
		return fmt.Errorf("generated VERSION = %q, want 2.0", value)
	}
	if options.reply {
		if value := strictAvailabilityPrivacyPropertyValue(root, "METHOD"); !strings.EqualFold(value, "REPLY") {
			return fmt.Errorf("generated METHOD = %q, want REPLY", value)
		}
	} else if len(strictAvailabilityProperties(root, "METHOD")) != 0 {
		return fmt.Errorf("generated REPORT contains METHOD")
	}
	component := root.children[0]
	if len(component.children) != 0 {
		return fmt.Errorf("generated VFREEBUSY contains nested components")
	}
	allowed := []string{"UID", "DTSTAMP", "DTSTART", "DTEND", "FREEBUSY"}
	required := []string{"UID", "DTSTAMP", "DTSTART", "DTEND"}
	if options.reply {
		allowed = append(allowed, "ORGANIZER", "ATTENDEE")
		required = append(required, "ORGANIZER", "ATTENDEE")
	}
	if err := strictAvailabilityPrivacyCheckProperties(component, allowed, required); err != nil {
		return err
	}
	uid := strictAvailabilityPrivacyPropertyValue(component, "UID")
	if uid == "" {
		return fmt.Errorf("generated UID is empty")
	}
	for _, source := range options.sourceUIDs {
		if uid == source {
			return fmt.Errorf("generated UID copies source object UID %s", source)
		}
	}
	if options.reply {
		for _, expected := range []struct{ name, value string }{{"UID", options.uid}, {"ORGANIZER", options.organizer}, {"ATTENDEE", options.recipient}, {"DTSTART", options.query.start}, {"DTEND", options.query.end}} {
			if value := strictAvailabilityPrivacyPropertyValue(component, expected.name); value != expected.value {
				return fmt.Errorf("generated %s = %q, want %q", expected.name, value, expected.value)
			}
		}
	} else {
		if value := strictAvailabilityPrivacyPropertyValue(component, "DTSTART"); value != options.query.start {
			return fmt.Errorf("generated DTSTART = %q, want %q", value, options.query.start)
		}
		if value := strictAvailabilityPrivacyPropertyValue(component, "DTEND"); value != options.query.end {
			return fmt.Errorf("generated DTEND = %q, want %q", value, options.query.end)
		}
	}
	stamp := strictAvailabilityPrivacyPropertyValue(component, "DTSTAMP")
	parsed, err := strictAvailabilityParseTime(stamp)
	if err != nil || !strings.HasSuffix(strings.ToUpper(stamp), "Z") || parsed.IsZero() {
		return fmt.Errorf("generated DTSTAMP %q is not UTC", stamp)
	}
	if stamp == "20260101T000000Z" {
		return fmt.Errorf("generated DTSTAMP copies the source objects")
	}
	return nil
}

func strictAvailabilityPrivacyCheck(t *harness.T, label string, body []byte, options strictAvailabilityPrivacyResponse) error {
	if err := strictAvailabilityPrivacyValidateResponse(body, options); err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	if !strictAvailabilityExpectPeriods(t, label, body, options.query.want) {
		return fmt.Errorf("%s periods differ", label)
	}
	return nil
}

func strictAvailabilityPrivacyReport(ctx context.Context, t *harness.T, calendar string, options strictAvailabilityPrivacyResponse) error {
	label := "19g.10a REPORT " + options.query.name
	response, err := t.Fixtures.RequestNoRedirect(ctx, "REPORT", calendar, dav.FreeBusyQueryBody(options.query.start, options.query.end), map[string]string{"Depth": "1"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return strictAvailabilityPrivacyCheck(t, label, response.Body, options)
}

func strictAvailabilityPrivacySecondReport(ctx context.Context, t *harness.T, fixture *strictAvailabilityOverlaySecondFixture, options strictAvailabilityPrivacyResponse) ([]strictAvailabilityPeriod, error) {
	label := "19g.10a second-user REPORT " + options.query.name
	response, err := strictAvailabilitySecondRequest(ctx, t, fixture.home, "REPORT", fixture.calendar, dav.FreeBusyQueryBody(options.query.start, options.query.end))
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return nil, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	if err := strictAvailabilityPrivacyCheck(t, label, response.Body, options); err != nil {
		return nil, err
	}
	periods, err := strictAvailabilityPeriods(response.Body)
	if err != nil {
		return nil, err
	}
	return strictAvailabilityCanonicalPeriods(periods), nil
}

func strictAvailabilityPrivacyPost(ctx context.Context, t *harness.T, options strictAvailabilityPrivacyResponse) ([]strictAvailabilityPeriod, error) {
	label := "19g.10a iTIP " + options.query.name
	request := strictAvailabilityOverlayRequestBody(options.uid, options.organizer, options.recipient, options.query)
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
		if href == options.recipient || strictSameHref(href, options.recipient) {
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
	if err := strictAvailabilityPrivacyCheck(t, label+" reply", normalized, options); err != nil {
		return nil, err
	}
	periods, err := strictAvailabilityPeriods(normalized)
	if err != nil {
		return nil, err
	}
	return strictAvailabilityCanonicalPeriods(periods), nil
}

func strictAvailabilityPrivacyObjectRun(ctx context.Context, t *harness.T) error {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-privacy-object")
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-privacy-object-%x", t.Fixtures.RNG().Uint64())
	path := calendar + "/availability.ics"
	removed := map[string]bool{}
	if err := strictAvailabilityPut(ctx, t, path, strictAvailabilityPrivacyAvailability(prefix, removed), "19g.10a private object"); err != nil {
		return err
	}
	for _, name := range strictAvailabilityPrivacyProperties() {
		removed[name] = true
		body := strictAvailabilityPrivacyAvailability(prefix, removed)
		response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return err
		}
		label := "19g.10a remove " + name
		strictNoteStatus(t, label, response)
		if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
			t.Errorf("%s returned HTTP %d, want 200 or 204", label, response.Status)
			return fmt.Errorf("%s returned HTTP %d", label, response.Status)
		}
		stored, err := strictAvailabilityGet(ctx, t, path, label)
		if err != nil {
			return err
		}
		if !strictAvailabilitySameDocument(body, stored) {
			t.Errorf("%s stored object differs", label)
			return fmt.Errorf("%s stored object differs", label)
		}
		if err := strictAvailabilityValidateDocument(stored, 1); err != nil {
			t.Errorf("%s stored object: %v", label, err)
			return err
		}
		root, err := strictAvailabilityParseComponent(stored)
		if err != nil {
			return err
		}
		var walk func(*strictAvailabilityComponent) error
		walk = func(component *strictAvailabilityComponent) error {
			for _, property := range component.properties {
				if property.name == name {
					return fmt.Errorf("%s remains in %s", name, component.name)
				}
			}
			for _, child := range component.children {
				if err := walk(child); err != nil {
					return err
				}
			}
			return nil
		}
		if err := walk(root); err != nil {
			t.Errorf("%s: %v", label, err)
			return err
		}
	}
	documents := []strictAvailabilityOverlayDocument{{name: "availability", kind: "availability", body: strictAvailabilityPrivacyAvailability(prefix, removed)}}
	sourceUIDs, err := strictAvailabilityPrivacySourceUIDs(documents)
	if err != nil {
		return err
	}
	query := strictAvailabilityOverlayQuery{name: "sanitized", start: "20260202T000000Z", end: "20260203T000000Z", want: strictAvailabilityRangePeriods(
		"20260202T000000Z", "20260202T080000Z", "BUSY-UNAVAILABLE",
		"20260202T180000Z", "20260202T230000Z", "BUSY-UNAVAILABLE",
	)}
	return strictAvailabilityPrivacyReport(ctx, t, calendar, strictAvailabilityPrivacyResponse{query: query, sourceUIDs: sourceUIDs})
}

func strictAvailabilityPrivacyPropertyRun(ctx context.Context, t *harness.T) error {
	inbox := t.Feats.ScheduleInboxURL
	original, present, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
	if err != nil {
		return err
	}
	dirty := true
	defer func() {
		if !dirty {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictAvailabilityRestoreProperty(cleanupCtx, t, inbox, original, present); err != nil {
			t.Errorf("19g.10a deferred property restoration: %v", err)
		}
	}()
	prefix := fmt.Sprintf("availability-privacy-property-%x", t.Fixtures.RNG().Uint64())
	removed := map[string]bool{}
	value := string(strictAvailabilityPrivacyAvailability(prefix, removed))
	response, err := strictAvailabilityWriteProperty(ctx, t, inbox, &value)
	if err != nil {
		return err
	}
	outcome := strictAvailabilityPropertyPatch(t, "19g.10a set private property", inbox, response)
	if outcome == "protected" {
		got, found, readErr := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
		if readErr != nil {
			return readErr
		}
		if found != present || present && !strictTimezoneSemanticEqual(got, original) {
			t.Errorf("19g.10a protected property changed")
			return fmt.Errorf("19g.10a protected property changed")
		}
		dirty = false
		return fmt.Errorf("calendar-availability is protected: %w", fixtures.ErrUnsupported)
	}
	if outcome != "success" {
		return fmt.Errorf("19g.10a private property set returned %s", outcome)
	}
	verify := func(expected, label string) error {
		got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
		if err != nil {
			return err
		}
		if !found || !strictTimezoneSemanticEqual(got, expected) {
			t.Errorf("%s property differs", label)
			return fmt.Errorf("%s property differs", label)
		}
		return strictAvailabilityValidateDocument([]byte(got), 1)
	}
	if err := verify(value, "19g.10a initial private property"); err != nil {
		return err
	}
	for _, name := range strictAvailabilityPrivacyProperties() {
		removed[name] = true
		value = string(strictAvailabilityPrivacyAvailability(prefix, removed))
		response, err := strictAvailabilityWriteProperty(ctx, t, inbox, &value)
		if err != nil {
			return err
		}
		label := "19g.10a property remove " + name
		if outcome := strictAvailabilityPropertyPatch(t, label, inbox, response); outcome != "success" {
			t.Errorf("%s returned %s; nonessential property removal is required", label, outcome)
			return fmt.Errorf("%s returned %s", label, outcome)
		}
		if err := verify(value, label); err != nil {
			return err
		}
	}
	if err := strictAvailabilityRestoreProperty(ctx, t, inbox, original, present); err != nil {
		return err
	}
	dirty = false
	return nil
}

func strictAvailabilityPrivacyReportRun(ctx context.Context, t *harness.T) error {
	required := []string{"VAVAILABILITY", "VEVENT", "VFREEBUSY"}
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-privacy-report", required...)
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-privacy-report-%x", t.Fixtures.RNG().Uint64())
	documents := strictAvailabilityPrivacyDocuments(prefix)
	if err := strictAvailabilityOverlayStoreFirst(ctx, t, calendar, documents); err != nil {
		return err
	}
	sourceUIDs, err := strictAvailabilityPrivacySourceUIDs(documents)
	if err != nil {
		return err
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		if err := strictAvailabilityPrivacyReport(ctx, t, calendar, strictAvailabilityPrivacyResponse{query: query, sourceUIDs: sourceUIDs}); err != nil {
			return err
		}
	}
	return nil
}

func strictAvailabilityPrivacyITIPRun(ctx context.Context, t *harness.T) error {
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
	prefix := fmt.Sprintf("availability-privacy-itip-%x", t.Fixtures.RNG().Uint64())
	documents := strictAvailabilityPrivacyDocuments(prefix)
	fixture, err := strictAvailabilityOverlayCreateSecondFixture(ctx, t, second.home, "strict-availability-privacy-itip", required, documents)
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		fixture.cleanup(cleanupCtx, t)
	}()
	sourceUIDs, err := strictAvailabilityPrivacySourceUIDs(documents)
	if err != nil {
		return err
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		options := strictAvailabilityPrivacyResponse{query: query, sourceUIDs: sourceUIDs}
		reported, err := strictAvailabilityPrivacySecondReport(ctx, t, fixture, options)
		if err != nil {
			return err
		}
		replyOptions := options
		replyOptions.reply = true
		replyOptions.uid = prefix + "-" + query.name
		replyOptions.organizer = second.organizer
		replyOptions.recipient = second.recipient
		replied, err := strictAvailabilityPrivacyPost(ctx, t, replyOptions)
		if err != nil {
			return err
		}
		if !strictAvailabilityOverlayPeriodsEqual(reported, replied) {
			t.Errorf("19g.10a %s REPORT and reply periods differ", query.name)
			return fmt.Errorf("19g.10a %s REPORT and reply periods differ", query.name)
		}
	}
	if err := fixture.verifyStored(ctx, t, "19g.10a post-iTIP read-back"); err != nil {
		return err
	}
	if err := property.verify(ctx, t, "", false, "19g.10a baseline property"); err != nil {
		return err
	}
	return property.restore(ctx, t)
}

func strictAvailabilityPrivacyInboxRun(ctx context.Context, t *harness.T) error {
	second, err := strictAvailabilityOverlaySecondContext(ctx, t)
	if err != nil {
		return err
	}
	property, err := strictAvailabilityOverlayReadProperty(ctx, t, second.inbox)
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-privacy-inbox-%x", t.Fixtures.RNG().Uint64())
	documents := strictAvailabilityPrivacyDocuments(prefix)
	value := string(documents[0].body)
	property.dirty = true
	defer property.restoreDeferred(t)
	outcome, err := property.write(ctx, t, &value, "19g.10a set private Inbox availability")
	if err != nil {
		return err
	}
	if outcome == "protected" {
		if err := property.verify(ctx, t, property.original, property.present, "19g.10a protected property"); err != nil {
			return err
		}
		property.dirty = false
		return fmt.Errorf("calendar-availability is protected: %w", fixtures.ErrUnsupported)
	}
	if outcome != "success" {
		return fmt.Errorf("19g.10a private Inbox property set returned %s", outcome)
	}
	if err := property.verify(ctx, t, value, true, "19g.10a private Inbox property"); err != nil {
		return err
	}
	required := []string{"VEVENT", "VFREEBUSY"}
	fixture, err := strictAvailabilityOverlayCreateSecondFixture(ctx, t, second.home, "strict-availability-privacy-inbox", required, documents[1:])
	if err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		fixture.cleanup(cleanupCtx, t)
	}()
	sourceUIDs, err := strictAvailabilityPrivacySourceUIDs(documents)
	if err != nil {
		return err
	}
	for _, query := range strictAvailabilityOverlayQueries() {
		options := strictAvailabilityPrivacyResponse{reply: true, uid: prefix + "-" + query.name, organizer: second.organizer, recipient: second.recipient, query: query, sourceUIDs: sourceUIDs}
		if _, err := strictAvailabilityPrivacyPost(ctx, t, options); err != nil {
			return err
		}
	}
	if err := fixture.verifyStored(ctx, t, "19g.10a post-Inbox-iTIP read-back"); err != nil {
		return err
	}
	if err := property.verify(ctx, t, value, true, "19g.10a preserved private property"); err != nil {
		return err
	}
	return property.restore(ctx, t)
}
