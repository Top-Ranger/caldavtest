package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictAvailabilityInvalidProbe struct {
	name         string
	precondition string
}

func strictAvailabilityInvalidProbes() []strictAvailabilityInvalidProbe {
	return []strictAvailabilityInvalidProbe{
		{name: "missing-uid", precondition: "valid-calendar-data"},
		{name: "duplicate-uid", precondition: "valid-calendar-data"},
		{name: "missing-dtstamp", precondition: "valid-calendar-data"},
		{name: "end-duration", precondition: "valid-calendar-data"},
		{name: "duration-no-start", precondition: "valid-calendar-data"},
		{name: "end-before-start", precondition: "valid-calendar-data"},
		{name: "floating-start", precondition: "valid-calendar-data"},
		{name: "available-missing-uid", precondition: "valid-calendar-data"},
		{name: "available-missing-start", precondition: "valid-calendar-data"},
		{name: "available-end-duration", precondition: "valid-calendar-data"},
		{name: "available-end-before-start", precondition: "valid-calendar-data"},
		{name: "nested-event", precondition: "valid-calendar-data"},
		{name: "multiple-availability", precondition: "valid-calendar-object-resource"},
		{name: "mixed-top-level", precondition: "valid-calendar-object-resource"},
		{name: "missing-zone", precondition: "valid-calendar-object-resource"},
	}
}

func strictAvailabilityInvalidDocument(uid, name string) []byte {
	body := string(strictAvailabilityDocument(uid))
	replace := func(old, new string) { body = strings.Replace(body, old, new, 1) }
	switch name {
	case "missing-uid":
		replace("UID:"+uid+"\r\n", "")
	case "duplicate-uid":
		replace("UID:"+uid+"\r\n", "UID:"+uid+"\r\nUID:"+uid+"\r\n")
	case "missing-dtstamp":
		replace("DTSTAMP:20260101T000000Z\r\n", "")
	case "end-duration":
		replace("END:VAVAILABILITY", "DURATION:PT1H\r\nEND:VAVAILABILITY")
	case "duration-no-start":
		replace("DTSTART:20260202T000000Z\r\n", "")
		replace("DTEND:20260203T000000Z\r\n", "")
		replace("END:VAVAILABILITY", "DURATION:PT1H\r\nEND:VAVAILABILITY")
	case "end-before-start":
		replace("DTEND:20260203T000000Z", "DTEND:20260201T000000Z")
	case "floating-start":
		replace("DTSTART:20260202T000000Z", "DTSTART:20260202T000000")
	case "available-missing-uid":
		replace("UID:"+uid+"-available\r\n", "")
	case "available-missing-start":
		replace("DTSTART:20260202T090000Z\r\n", "")
	case "available-end-duration":
		replace("END:AVAILABLE", "DURATION:PT1H\r\nEND:AVAILABLE")
	case "available-end-before-start":
		replace("DTEND:20260202T170000Z", "DTEND:20260202T080000Z")
	case "nested-event":
		replace("END:VAVAILABILITY", "BEGIN:VEVENT\r\nUID:"+uid+"-nested\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T100000Z\r\nEND:VEVENT\r\nEND:VAVAILABILITY")
	case "multiple-availability":
		replace("END:VCALENDAR", "BEGIN:VAVAILABILITY\r\nUID:"+uid+"-second\r\nDTSTAMP:20260101T000000Z\r\nEND:VAVAILABILITY\r\nEND:VCALENDAR")
	case "mixed-top-level":
		replace("END:VCALENDAR", "BEGIN:VEVENT\r\nUID:"+uid+"-event\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T100000Z\r\nEND:VEVENT\r\nEND:VCALENDAR")
	case "missing-zone":
		replace("DTSTART:20260202T000000Z", "DTSTART;TZID=Caldavtest-Missing:20260202T000000")
	}
	return []byte(body)
}

func strictAvailabilityInvalidControlPeriods() []strictAvailabilityPeriod {
	return strictAvailabilityRangePeriods(
		"20260202T000000Z", "20260202T090000Z", "BUSY-UNAVAILABLE",
		"20260202T170000Z", "20260203T000000Z", "BUSY-UNAVAILABLE",
	)
}

func strictAvailabilityInvalidPrivateDocument(uid string) []byte {
	body := string(strictAvailabilityDocument(uid))
	body = strings.Replace(body, "BUSYTYPE:BUSY-UNAVAILABLE\r\n", "BUSYTYPE:BUSY-UNAVAILABLE\r\nSUMMARY:Private availability summary\r\nLOCATION:Private location\r\nDESCRIPTION:Private description\r\nX-CALDAVTEST-PRIVATE:Private extension\r\n", 1)
	body = strings.Replace(body, "DTSTART:20260202T090000Z\r\n", "SUMMARY:Private available summary\r\nDESCRIPTION:Private available description\r\nDTSTART:20260202T090000Z\r\n", 1)
	return []byte(body)
}

func strictAvailabilityInvalidReport(ctx context.Context, t *harness.T, calendar, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "REPORT", calendar, dav.FreeBusyQueryBody("20260202T000000Z", "20260203T000000Z"), map[string]string{"Depth": "1"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" REPORT", response)
	if response.Status != http.StatusOK {
		t.Errorf("%s REPORT returned HTTP %d, want 200", label, response.Status)
		return fmt.Errorf("%s REPORT returned HTTP %d", label, response.Status)
	}
	upper := strings.ToUpper(string(response.Body))
	for _, marker := range []string{"PRIVATE AVAILABILITY", "PRIVATE LOCATION", "PRIVATE DESCRIPTION", "PRIVATE AVAILABLE", "X-CALDAVTEST-PRIVATE"} {
		if strings.Contains(upper, marker) {
			t.Errorf("%s free-busy response leaked private marker %s", label, marker)
			return fmt.Errorf("%s free-busy response leaked private data", label)
		}
	}
	if !strictAvailabilityExpectPeriods(t, label, response.Body, strictAvailabilityInvalidControlPeriods()) {
		return fmt.Errorf("%s free-busy response differs", label)
	}
	return nil
}

func strictAvailabilityInvalidVerifyAll(ctx context.Context, t *harness.T, paths []string, bodies [][]byte) error {
	for index, path := range paths {
		if err := strictAvailabilityComplexityVerifyStored(ctx, t, path, bodies[index], "19g.10 preserved object"); err != nil {
			return err
		}
	}
	return nil
}

func strictAvailabilityInvalidPut(ctx context.Context, t *harness.T, path string, body []byte, label, precondition string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	if !strictExpectErrorIn(t, label, response, caldavNamespace, precondition, http.StatusForbidden, http.StatusConflict) {
		return fmt.Errorf("%s returned an invalid rejection", label)
	}
	return nil
}

func strictAvailabilityInvalidStoredRun(ctx context.Context, t *harness.T) error {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-invalid")
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-invalid-%x", t.Fixtures.RNG().Uint64())
	control := calendar + "/control.ics"
	controlBody := strictAvailabilityInvalidPrivateDocument(prefix + "-control@caldavtest.local")
	if err := strictAvailabilityPut(ctx, t, control, controlBody, "19g.10 valid control"); err != nil {
		return err
	}
	if err := strictAvailabilityComplexityVerifyStored(ctx, t, control, controlBody, "19g.10 valid control"); err != nil {
		return err
	}
	if err := strictAvailabilityInvalidReport(ctx, t, calendar, "19g.10 initial control"); err != nil {
		return err
	}
	for _, probe := range strictAvailabilityInvalidProbes() {
		uid := prefix + "-" + probe.name + "@caldavtest.local"
		body := strictAvailabilityInvalidDocument(uid, probe.name)
		create := calendar + "/" + probe.name + "-create.ics"
		if err := strictAvailabilityPreflightAbsent(ctx, t, create, "19g.10 "+probe.name+" create"); err != nil {
			return err
		}
		t.Fixtures.Track(create)
		if err := strictAvailabilityInvalidPut(ctx, t, create, body, "19g.10 "+probe.name+" create", probe.precondition); err != nil {
			return err
		}
		if err := strictAvailabilityPreflightAbsent(ctx, t, create, "19g.10 "+probe.name+" created absence"); err != nil {
			return err
		}
		overwrite := calendar + "/" + probe.name + "-overwrite.ics"
		baseline := strictAvailabilityDocument(uid + "-baseline")
		if err := strictAvailabilityPut(ctx, t, overwrite, baseline, "19g.10 "+probe.name+" baseline"); err != nil {
			return err
		}
		if err := strictAvailabilityInvalidPut(ctx, t, overwrite, body, "19g.10 "+probe.name+" overwrite", probe.precondition); err != nil {
			return err
		}
		if err := strictAvailabilityComplexityVerifyStored(ctx, t, overwrite, baseline, "19g.10 "+probe.name+" rollback"); err != nil {
			return err
		}
	}
	if err := strictAvailabilityComplexityVerifyStored(ctx, t, control, controlBody, "19g.10 preserved control"); err != nil {
		return err
	}
	return strictAvailabilityInvalidReport(ctx, t, calendar, "19g.10 final control")
}

func strictAvailabilityInvalidPropertyResponse(t *harness.T, label, inbox string, response *client.Response) bool {
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusMultiStatus {
		multistatus, err := dav.ParseMultistatus(response.Body)
		if err != nil {
			t.Errorf("%s: malformed multistatus: %v", label, err)
			return false
		}
		target := strictResponse(t, multistatus, inbox, label)
		if target == nil {
			return false
		}
		propstat := strictPropstat(target, caldavNamespace, "calendar-availability")
		if propstat == nil {
			t.Errorf("%s: missing calendar-availability propstat", label)
			return false
		}
		code := strictStatusCode(t, label, propstat.Status)
		if code < 400 || code >= 500 || code == http.StatusUnauthorized || code == http.StatusNotFound {
			t.Errorf("%s: propstat status %d is not an applicable rejection", label, code)
			return false
		}
		strictExpectNo200Propstats(t, label, target)
		return true
	}
	if response.Status < 400 || response.Status >= 500 || response.Status == http.StatusUnauthorized || response.Status == http.StatusNotFound {
		t.Errorf("%s: HTTP %d is not an applicable rejection", label, response.Status)
		return false
	}
	if len(response.Body) != 0 {
		root, err := strictParseXML(response.Body)
		if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
			t.Errorf("%s: high-level rejection lacks well-formed DAV:error", label)
			return false
		}
	}
	return true
}

func strictAvailabilityInvalidPropertyRun(ctx context.Context, t *harness.T) error {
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
			t.Errorf("19g.10 deferred property restoration: %v", err)
		}
	}()
	prefix := fmt.Sprintf("availability-invalid-property-%x", t.Fixtures.RNG().Uint64())
	baseline := string(strictAvailabilityDocument(prefix + "-baseline@caldavtest.local"))
	response, err := strictAvailabilityWriteProperty(ctx, t, inbox, &baseline)
	if err != nil {
		return err
	}
	outcome := strictAvailabilityPropertyPatch(t, "19g.10 valid property control", inbox, response)
	if outcome == "protected" {
		got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
		if err != nil {
			return err
		}
		if found != present || present && !strictTimezoneSemanticEqual(got, original) {
			t.Errorf("19g.10 protected control changed the original property")
			return fmt.Errorf("19g.10 protected control changed state")
		}
		dirty = false
		return harness.NotApplicablef("19g.10 invalid property updates are inapplicable because the property is protected")
	}
	if outcome != "success" {
		return fmt.Errorf("19g.10 valid property control returned %s", outcome)
	}
	verify := func(label string) error {
		got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
		if err != nil {
			return err
		}
		if !found || !strictTimezoneSemanticEqual(got, baseline) {
			t.Errorf("%s: prior property value changed", label)
			return fmt.Errorf("%s: prior property value changed", label)
		}
		return nil
	}
	if err := verify("19g.10 property baseline"); err != nil {
		return err
	}
	for _, name := range []string{"missing-uid", "end-duration", "floating-start", "nested-event", "multiple-availability", "mixed-top-level"} {
		value := string(strictAvailabilityInvalidDocument(prefix+"-"+name+"@caldavtest.local", name))
		response, err := strictAvailabilityWriteProperty(ctx, t, inbox, &value)
		if err != nil {
			return err
		}
		if !strictAvailabilityInvalidPropertyResponse(t, "19g.10 invalid property "+name, inbox, response) {
			return fmt.Errorf("19g.10 invalid property %s returned an invalid rejection", name)
		}
		if err := verify("19g.10 invalid property " + name); err != nil {
			return err
		}
	}
	if err := strictAvailabilityRestoreProperty(ctx, t, inbox, original, present); err != nil {
		return err
	}
	dirty = false
	return nil
}

func strictAvailabilityInvalidComplexityRun(ctx context.Context, t *harness.T) error {
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-invalid-complexity")
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-invalid-complexity-%x", t.Fixtures.RNG().Uint64())
	control := calendar + "/control.ics"
	controlBody := strictAvailabilityInvalidPrivateDocument(prefix + "-control@caldavtest.local")
	if err := strictAvailabilityPut(ctx, t, control, controlBody, "19g.10 complexity control"); err != nil {
		return err
	}
	paths := []string{control}
	bodies := [][]byte{controlBody}
	verify := func(label string) error {
		if err := strictAvailabilityInvalidVerifyAll(ctx, t, paths, bodies); err != nil {
			return err
		}
		return strictAvailabilityInvalidReport(ctx, t, calendar, label)
	}
	if err := verify("19g.10 complexity initial control"); err != nil {
		return err
	}
	for count := 2; count <= 16; count++ {
		candidate := fmt.Sprintf("%s/candidate-%d.ics", calendar, count)
		body := strictAvailabilityInvalidPrivateDocument(fmt.Sprintf("%s-%d@caldavtest.local", prefix, count))
		if err := strictAvailabilityPreflightAbsent(ctx, t, candidate, "19g.10 complexity candidate"); err != nil {
			return err
		}
		t.Fixtures.Track(candidate)
		response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", candidate, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return err
		}
		strictNoteStatus(t, fmt.Sprintf("19g.10 complexity %d PUT", count), response)
		if response.Status == http.StatusCreated {
			if err := strictAvailabilityComplexityVerifyStored(ctx, t, candidate, body, "19g.10 accepted candidate"); err != nil {
				return err
			}
			paths = append(paths, candidate)
			bodies = append(bodies, body)
			if err := verify(fmt.Sprintf("19g.10 complexity accepted %d", count)); err != nil {
				return err
			}
			continue
		}
		if response.Status < 400 || response.Status >= 500 || response.Status == http.StatusUnauthorized {
			t.Errorf("19g.10 complexity %d returned HTTP %d", count, response.Status)
			return fmt.Errorf("19g.10 complexity probe returned HTTP %d", response.Status)
		}
		if err := strictAvailabilityPreflightAbsent(ctx, t, candidate, "19g.10 refused candidate absence"); err != nil {
			return err
		}
		if err := verify(fmt.Sprintf("19g.10 complexity refused %d", count)); err != nil {
			return err
		}
		if response.Status == http.StatusRequestEntityTooLarge || response.Status == http.StatusInsufficientStorage {
			t.Notef("19g.10 complexity limited with HTTP %d at %d stored components", response.Status, count)
			return nil
		}
		return harness.NotApplicablef("19g.10 complexity limit inconclusive: HTTP %d at %d stored components", response.Status, count)
	}
	return harness.NotApplicablef("19g.10 complexity limit not established through 16 stored components")
}

func strictAvailabilityInvalidUnauthorizedRequired(f *discovery.Features) bool {
	return strictAvailabilityRequired(f) && aclRequired(f) && twoUsersRequired(f)
}

func strictAvailabilityInvalidDenial(t *harness.T, label string, response *client.Response) bool {
	if response.Status == http.StatusNotFound {
		strictNoteStatus(t, label, response)
		t.Notef("%s: server hid the protected resource with 404", label)
		return true
	}
	return strictExpectNeedPrivileges(t, label, response)
}

func strictAvailabilityInvalidPropertyDenial(t *harness.T, label, inbox string, response *client.Response) bool {
	if response.Status != http.StatusMultiStatus {
		return strictAvailabilityInvalidDenial(t, label, response)
	}
	strictNoteStatus(t, label, response)
	multistatus, err := dav.ParseMultistatus(response.Body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return false
	}
	target := strictResponse(t, multistatus, inbox, label)
	if target == nil {
		return false
	}
	propstat := strictPropstat(target, caldavNamespace, "calendar-availability")
	if propstat == nil {
		t.Errorf("%s: missing calendar-availability propstat", label)
		return false
	}
	code := strictStatusCode(t, label, propstat.Status)
	if code < 400 || code >= 500 {
		t.Errorf("%s: propstat status %d is not a denial", label, code)
		return false
	}
	strictExpectNo200Propstats(t, label, target)
	needed, err := strictHasXMLElement(response.Body, davNamespace, "need-privileges")
	if err != nil || !needed {
		t.Errorf("%s: 207 denial omits DAV:need-privileges", label)
		return false
	}
	return true
}

func strictAvailabilityInvalidReadACL(principal string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + xmlEsc(principal) + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
}

func strictAvailabilityInvalidWritePrivilege(property *strictXMLNode) bool {
	for _, name := range []string{"all", "write", "write-acl", "write-content", "write-properties"} {
		if strictXMLDescendant(property, davNamespace, name) != nil {
			return true
		}
	}
	return false
}

func strictAvailabilityInvalidUnauthorizedRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	calendar, err := strictAvailabilityCalendar(ctx, t, "strict-availability-unauthorized")
	if err != nil {
		return err
	}
	prefix := fmt.Sprintf("availability-unauthorized-%x", t.Fixtures.RNG().Uint64())
	baselinePath := calendar + "/baseline.ics"
	baseline := strictAvailabilityInvalidPrivateDocument(prefix + "-baseline@caldavtest.local")
	if err := strictAvailabilityPut(ctx, t, baselinePath, baseline, "19g.10 unauthorized baseline"); err != nil {
		return err
	}
	principal, err := strictAvailabilitySecondPrincipal(ctx, t)
	if err != nil {
		return err
	}
	if principal == "" {
		return fmt.Errorf("second-user principal is missing: %w", fixtures.ErrUnsupported)
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", calendar, strictAvailabilityInvalidReadACL(principal), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.10 read-only ACL", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed {
		return fmt.Errorf("19g.10 read-only ACL fixture returned HTTP %d: %w", response.Status, fixtures.ErrUnsupported)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		t.Errorf("19g.10 read-only ACL returned HTTP %d", response.Status)
		return fmt.Errorf("19g.10 read-only ACL returned HTTP %d", response.Status)
	}
	read, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + baselinePath, NoRedirect: true})
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, "19g.10 second-user read control", read, http.StatusOK) {
		return fmt.Errorf("19g.10 read control failed")
	}
	attack := strictAvailabilityInvalidPrivateDocument(prefix + "-attack@caldavtest.local")
	candidate := calendar + "/attack.ics"
	if err := strictAvailabilityPreflightAbsent(ctx, t, candidate, "19g.10 unauthorized create"); err != nil {
		return err
	}
	t.Fixtures.Track(candidate)
	created, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: "/" + candidate, Body: attack, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	if !strictAvailabilityInvalidDenial(t, "19g.10 unauthorized create", created) {
		return fmt.Errorf("19g.10 unauthorized create was not denied correctly")
	}
	if err := strictAvailabilityPreflightAbsent(ctx, t, candidate, "19g.10 unauthorized created absence"); err != nil {
		return err
	}
	overwritten, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: "/" + baselinePath, Body: attack, Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	if !strictAvailabilityInvalidDenial(t, "19g.10 unauthorized overwrite", overwritten) {
		return fmt.Errorf("19g.10 unauthorized overwrite was not denied correctly")
	}
	if err := strictAvailabilityComplexityVerifyStored(ctx, t, baselinePath, baseline, "19g.10 unauthorized overwrite rollback"); err != nil {
		return err
	}
	deleted, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: "/" + baselinePath, NoRedirect: true})
	if err != nil {
		return err
	}
	if !strictAvailabilityInvalidDenial(t, "19g.10 unauthorized delete", deleted) {
		return fmt.Errorf("19g.10 unauthorized delete was not denied correctly")
	}
	if err := strictAvailabilityComplexityVerifyStored(ctx, t, baselinePath, baseline, "19g.10 unauthorized delete rollback"); err != nil {
		return err
	}
	if err := strictAvailabilityInvalidReport(ctx, t, calendar, "19g.10 unauthorized final control"); err != nil {
		return err
	}
	if !t.Feats.Requires("calendar-auto-schedule") || t.Feats.ScheduleInboxURL == "" {
		t.Notef("19g.10 unauthorized Inbox profile skipped: auto-schedule Inbox is unavailable")
		return nil
	}
	inbox, err := strictAvailabilitySecondPath(t, "/", t.Feats.ScheduleInboxURL)
	if err != nil {
		return err
	}
	privileges, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: inbox, Body: dav.PropfindBody(false, "<D:current-user-privilege-set/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return err
	}
	if privileges.Status != http.StatusMultiStatus {
		t.Notef("19g.10 unauthorized Inbox profile skipped: privileges returned HTTP %d", privileges.Status)
		return nil
	}
	root, err := strictParseXML(privileges.Body)
	if err != nil {
		return err
	}
	target := strictXMLResponse(root, inbox)
	property := strictXMLProperty(target, davNamespace, "current-user-privilege-set", 200)
	if property == nil {
		t.Notef("19g.10 unauthorized Inbox profile skipped: current-user-privilege-set is unavailable")
		return nil
	}
	if strictAvailabilityInvalidWritePrivilege(property) {
		t.Notef("19g.10 unauthorized Inbox profile skipped: second user has write privileges")
		return nil
	}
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
			t.Errorf("19g.10 deferred unauthorized property restoration: %v", err)
		}
	}()
	value := string(attack)
	patched, err := t.Client2.Do(ctx, client.Request{Method: "PROPPATCH", Path: inbox, Body: dav.PropPatchSetBody(strictAvailabilityProperty(value)), Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	if !strictAvailabilityInvalidPropertyDenial(t, "19g.10 unauthorized Inbox PROPPATCH", inbox, patched) {
		return fmt.Errorf("19g.10 unauthorized Inbox PROPPATCH was not denied correctly")
	}
	got, found, err := strictReadCalendarPropertyWithClient(ctx, t.Client, inbox, caldavNamespace, "calendar-availability")
	if err != nil {
		return err
	}
	if found != present || present && !strictTimezoneSemanticEqual(got, original) {
		t.Errorf("19g.10 unauthorized Inbox PROPPATCH changed the original property")
		return fmt.Errorf("19g.10 unauthorized Inbox PROPPATCH changed state")
	}
	dirty = false
	return nil
}
