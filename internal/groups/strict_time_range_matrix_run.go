package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictTimeRangeResolveHref(t *harness.T, response *client.Response, href, label string) (string, error) {
	resolved, err := strictPrincipalSearchResolveResponse(t.Client, response, href)
	if err == nil {
		return resolved, nil
	}
	if strings.Contains(err.Error(), "cross-origin") {
		return "", harness.NotApplicablef("%s: cross-origin href was not followed", label)
	}
	return "", fmt.Errorf("%s: invalid response href", label)
}

func strictTimeRangeRedirectSkip(t *harness.T, response *client.Response, label string) error {
	location := response.Headers.Get("Location")
	if location == "" {
		return fmt.Errorf("%s returned HTTP %d without Location", label, response.Status)
	}
	if _, err := strictPrincipalSearchResolveResponse(t.Client, response, location); err != nil {
		if strings.Contains(err.Error(), "cross-origin") {
			return harness.NotApplicablef("%s: cross-origin Location was not followed", label)
		}
		return harness.NotApplicablef("%s: invalid Location was not followed", label)
	}
	return harness.NotApplicablef("%s: redirect Location was not followed", label)
}

func strictTimeRangeSnapshot(ctx context.Context, t *harness.T, path, label string) (map[string]string, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", strings.TrimPrefix(path, "/"), dav.PropfindBody(false, "<D:resourcetype/>", "<D:displayname/>", "<D:getetag/>"), map[string]string{"Depth": "1"})
	if err != nil {
		return nil, err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return nil, harness.NotApplicablef("%s returned HTTP %d", label, response.Status)
	}
	if response.Status >= 300 && response.Status < 400 {
		return nil, strictTimeRangeRedirectSkip(t, response, label)
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("%s returned HTTP %d, want 207", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: malformed multistatus: %w", label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("%s: response root is not DAV:multistatus", label)
	}
	members := map[string]string{}
	for _, item := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(item, davNamespace, "href"))
		if href == "" {
			return nil, fmt.Errorf("%s: response omitted DAV:href", label)
		}
		resolved, err := strictTimeRangeResolveHref(t, response, href, label)
		if err != nil {
			return nil, err
		}
		key := strictPrincipalMatchPath(resolved)
		if _, exists := members[key]; exists {
			return nil, fmt.Errorf("%s: duplicate member %s", label, key)
		}
		var properties []string
		for _, propstat := range strictXMLChildren(item, davNamespace, "propstat") {
			status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
			prop := strictXMLFirst(propstat, davNamespace, "prop")
			if prop == nil {
				continue
			}
			for _, property := range prop.Children {
				properties = append(properties, status+" "+strictLiveCanonical(property))
			}
		}
		sort.Strings(properties)
		members[key] = strings.Join(properties, "\n")
		if len(members) > 128 {
			return nil, harness.NotApplicablef("%s exceeds 128 discovered members", label)
		}
	}
	if _, ok := members[strictPrincipalMatchPath(path)]; !ok {
		return nil, fmt.Errorf("%s omitted target response %s", label, path)
	}
	return members, nil
}

func strictTimeRangeCompareSnapshot(before, after map[string]string, label string) error {
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("%s changed during refused setup or cleanup", label)
	}
	return nil
}

func strictTimeRangeAbsent(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "GET", strings.TrimPrefix(path, "/"), nil, nil)
	if err != nil {
		return err
	}
	if response.Status == http.StatusNotFound {
		return nil
	}
	if response.Status >= 200 && response.Status < 400 {
		return fmt.Errorf("%s remains present after refusal: GET returned HTTP %d", label, response.Status)
	}
	probe, probeErr := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", strings.TrimPrefix(path, "/"), dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if probeErr == nil && probe.Status == http.StatusNotFound {
		return nil
	}
	status := 0
	if probe != nil {
		status = probe.Status
	}
	return fmt.Errorf("%s absence could not be verified: GET %d PROPFIND %d (%v)", label, response.Status, status, probeErr)
}

func strictTimeRangeValidateHrefs(t *harness.T, response *client.Response, label string) error {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("%s: malformed multistatus: %w", label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return fmt.Errorf("%s: response root is not DAV:multistatus", label)
	}
	for _, item := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(item, davNamespace, "href"))
		if href == "" {
			return fmt.Errorf("%s: response omitted DAV:href", label)
		}
		if _, err := strictTimeRangeResolveHref(t, response, href, label); err != nil {
			return err
		}
	}
	return nil
}

func strictTimeRangeCalendarTimezone(ctx context.Context, t *harness.T, path string) (string, bool, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", strings.TrimPrefix(path, "/"), dav.PropfindBody(false, `<C:calendar-timezone xmlns:C="urn:ietf:params:xml:ns:caldav"/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return "", false, err
	}
	if response.Status >= 300 && response.Status < 400 {
		return "", false, strictTimeRangeRedirectSkip(t, response, "calendar-timezone PROPFIND")
	}
	if response.Status != http.StatusMultiStatus {
		return "", false, fmt.Errorf("calendar-timezone PROPFIND returned HTTP %d, want 207", response.Status)
	}
	if err := strictTimeRangeValidateHrefs(t, response, "calendar-timezone PROPFIND"); err != nil {
		return "", false, err
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return "", false, err
	}
	item := strictXMLResponse(root, path)
	if item == nil {
		return "", false, fmt.Errorf("calendar-timezone PROPFIND omitted target response")
	}
	if property := strictXMLProperty(item, caldavNamespace, "calendar-timezone", 200); property != nil {
		return strictXMLText(property), true, nil
	}
	if strictXMLProperty(item, caldavNamespace, "calendar-timezone", 404) != nil {
		return "", false, nil
	}
	return "", false, fmt.Errorf("calendar-timezone PROPFIND lacks a propstat for the property")
}

func strictTimeRangeRefusalStatus(status int) bool {
	switch status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusUnsupportedMediaType, http.StatusNotImplemented:
		return true
	default:
		return false
	}
}

func strictTimeRangeVerifyRefusal(ctx context.Context, t *harness.T, fixture *strictTimeRangeFixture, baseline map[string]string, home, label string) error {
	if err := strictTimeRangeAbsent(ctx, t, fixture.calendar, label); err != nil {
		return err
	}
	after, err := strictTimeRangeSnapshot(ctx, t, home, label+" home")
	if err != nil {
		return fmt.Errorf("%s home baseline unavailable after refusal: %v", label, err)
	}
	return strictTimeRangeCompareSnapshot(baseline, after, label+" home")
}

func strictTimeRangeCreateCalendar(ctx context.Context, t *harness.T, fixture *strictTimeRangeFixture, spec *strictTimeRangeSpec, home string, baseline map[string]string) (bool, error) {
	timezone := strictFilterTimezoneDocument(strictTimeRangeZone, strictTimeRangeZoneOffset)
	body := []byte(`<?xml version="1.0"?><C:mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype><D:displayname>` + xmlEsc(spec.name) + `</D:displayname><C:supported-calendar-component-set><C:comp name="` + spec.component + `"/></C:supported-calendar-component-set><C:calendar-timezone>` + xmlEsc(timezone) + `</C:calendar-timezone></D:prop></D:set></C:mkcalendar>`)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCALENDAR", strings.TrimPrefix(fixture.calendar, "/"), body, nil)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusCreated {
		stored, present, err := strictTimeRangeCalendarTimezone(ctx, t, fixture.calendar)
		if err != nil {
			return false, err
		}
		if !present {
			return false, fmt.Errorf("%s: MKCALENDAR omitted the requested calendar-timezone", spec.name)
		}
		if !strictTimezoneSemanticEqual(stored, timezone) {
			return false, fmt.Errorf("%s: calendar-timezone changed semantically during creation", spec.name)
		}
		return true, nil
	}
	if response.Status >= 300 && response.Status < 400 {
		skipErr := strictTimeRangeRedirectSkip(t, response, spec.name+" extended MKCALENDAR")
		if err := strictTimeRangeVerifyRefusal(ctx, t, fixture, baseline, home, spec.name+" redirected MKCALENDAR"); err != nil {
			return false, err
		}
		return false, skipErr
	}
	if !strictTimeRangeRefusalStatus(response.Status) {
		return false, fmt.Errorf("%s: extended MKCALENDAR returned HTTP %d, want 201 or a verified refusal", spec.name, response.Status)
	}
	if err := strictTimeRangeVerifyRefusal(ctx, t, fixture, baseline, home, spec.name+" extended MKCALENDAR refusal"); err != nil {
		return false, err
	}
	t.Notef("%s: calendar-timezone MKCALENDAR refused with HTTP %d; trying simple MKCALENDAR", spec.name, response.Status)
	response, err = t.Fixtures.RequestNoRedirect(ctx, "MKCALENDAR", strings.TrimPrefix(fixture.calendar, "/"), dav.MkcalendarBody(spec.name, spec.component), nil)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusCreated {
		t.Notef("%s: simple calendar created; floating, DATE, zoned, and request-timezone profiles are reduced", spec.name)
		return false, nil
	}
	if response.Status >= 300 && response.Status < 400 {
		skipErr := strictTimeRangeRedirectSkip(t, response, spec.name+" simple MKCALENDAR")
		if err := strictTimeRangeVerifyRefusal(ctx, t, fixture, baseline, home, spec.name+" redirected simple MKCALENDAR"); err != nil {
			return false, err
		}
		return false, skipErr
	}
	if strictTimeRangeRefusalStatus(response.Status) {
		if err := strictTimeRangeVerifyRefusal(ctx, t, fixture, baseline, home, spec.name+" simple MKCALENDAR refusal"); err != nil {
			return false, err
		}
		return false, harness.NotApplicablef("%s calendar setup refused with HTTP %d and unchanged state", spec.name, response.Status)
	}
	return false, fmt.Errorf("%s: simple MKCALENDAR returned HTTP %d, want 201 or a verified refusal", spec.name, response.Status)
}

func strictTimeRangeValidCalendarDataError(response *client.Response) error {
	if response.Status != http.StatusForbidden && response.Status != http.StatusConflict {
		return fmt.Errorf("returned HTTP %d, want 403/409", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed DAV:error XML: %w", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" || len(root.Children) != 1 {
		return fmt.Errorf("response is not one direct DAV:error precondition")
	}
	child := root.Children[0]
	if child.Name.Space != caldavNamespace || child.Name.Local != "valid-calendar-data" {
		return fmt.Errorf("direct precondition = {%s}%s, want CALDAV:valid-calendar-data", child.Name.Space, child.Name.Local)
	}
	return nil
}

func strictTimeRangeVerifyPUTUnchanged(ctx context.Context, t *harness.T, fixture *strictTimeRangeFixture, spec *strictTimeRangeSpec, home, path string, beforeCalendar, beforeHome map[string]string) error {
	label := spec.name + " PUT refusal"
	if err := strictTimeRangeAbsent(ctx, t, path, label); err != nil {
		return err
	}
	afterCalendar, err := strictTimeRangeSnapshot(ctx, t, fixture.calendar, label+" calendar")
	if err != nil {
		return fmt.Errorf("%s calendar baseline unavailable after refusal: %v", label, err)
	}
	afterHome, err := strictTimeRangeSnapshot(ctx, t, home, label+" home")
	if err != nil {
		return fmt.Errorf("%s home baseline unavailable after refusal: %v", label, err)
	}
	if err := strictTimeRangeCompareSnapshot(beforeCalendar, afterCalendar, label+" calendar"); err != nil {
		return err
	}
	return strictTimeRangeCompareSnapshot(beforeHome, afterHome, label+" home")
}

func strictTimeRangeSetupResources(ctx context.Context, t *harness.T, fixture *strictTimeRangeFixture, spec *strictTimeRangeSpec, home string) error {
	variants := spec.variants
	if !fixture.timezone {
		variants = nil
		for _, variant := range spec.variants {
			if variant == "utc" {
				variants = append(variants, variant)
			}
		}
	}
	for _, variant := range variants {
		uid := fmt.Sprintf("strict-time-range-%s-%s-%x@caldavtest.local", spec.name, variant, t.Fixtures.RNG().Uint64())
		var resources []strictTimeRangeResource
		if spec.resources != nil {
			resources = spec.resources(uid, variant)
		} else {
			resources = []strictTimeRangeResource{{body: spec.body(uid, variant)}}
		}
		variantOK := true
		for _, resource := range resources {
			key := strictTimeRangeKey(variant, resource.suffix)
			name := spec.name + "-" + variant
			if resource.suffix != "" {
				name += "-" + resource.suffix
			}
			path := fixtures.JoinPath(fixture.calendar, name+".ics")
			fixture.resources = append(fixture.resources, path)
			t.Fixtures.Track(path)
			beforeCalendar, err := strictTimeRangeSnapshot(ctx, t, fixture.calendar, spec.name+" pre-PUT calendar")
			if err != nil {
				return err
			}
			beforeHome, err := strictTimeRangeSnapshot(ctx, t, home, spec.name+" pre-PUT home")
			if err != nil {
				return err
			}
			response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", strings.TrimPrefix(path, "/"), resource.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
			if err != nil {
				return err
			}
			if response.Status == http.StatusOK || response.Status == http.StatusCreated || response.Status == http.StatusNoContent {
				fixture.paths[key] = path
				fixture.uids[key] = uid
				continue
			}
			if response.Status >= 300 && response.Status < 400 {
				skipErr := strictTimeRangeRedirectSkip(t, response, spec.name+"/"+variant+" PUT")
				if !errors.Is(skipErr, harness.ErrNotApplicable) {
					return skipErr
				}
				if err := strictTimeRangeVerifyPUTUnchanged(ctx, t, fixture, spec, home, path, beforeCalendar, beforeHome); err != nil {
					return err
				}
				t.Notef("%s/%s: %v; variant skipped", spec.name, variant, skipErr)
				variantOK = false
				break
			}
			if spec.adaptive && (response.Status == http.StatusForbidden || response.Status == http.StatusConflict) {
				if preconditionErr := strictTimeRangeValidCalendarDataError(response); preconditionErr == nil {
					if err := strictTimeRangeVerifyPUTUnchanged(ctx, t, fixture, spec, home, path, beforeCalendar, beforeHome); err != nil {
						return err
					}
					t.Notef("%s/%s: adaptive fixture refused with CALDAV:valid-calendar-data and unchanged state; variant skipped", spec.name, variant)
					variantOK = false
					break
				} else {
					return fmt.Errorf("%s/%s: adaptive PUT refusal has wrong precondition: %w", spec.name, variant, preconditionErr)
				}
			}
			return fmt.Errorf("%s/%s: PUT returned HTTP %d for an ordinary valid fixture", spec.name, variant, response.Status)
		}
		if variantOK {
			fixture.variants = append(fixture.variants, variant)
		}
	}
	return nil
}

func strictTimeRangeFilterWithoutTime(spec *strictTimeRangeSpec) string {
	parent := `<C:comp-filter name="` + spec.component + `"/>`
	switch spec.kind {
	case strictTimeRangePropertyFilter:
		parent = `<C:comp-filter name="` + spec.component + `"><C:prop-filter name="` + spec.property + `"/></C:comp-filter>`
	case strictTimeRangeAlarmFilter:
		parent = `<C:comp-filter name="` + spec.component + `"><C:comp-filter name="VALARM"/></C:comp-filter>`
	}
	return `<C:comp-filter name="VCALENDAR">` + parent + `</C:comp-filter>`
}

func strictTimeRangeQueryBody(filter, timezone, data string) []byte {
	timezoneXML := ""
	if timezone != "" {
		timezoneXML = `<C:timezone>` + xmlEsc(timezone) + `</C:timezone>`
	}
	prop := `<D:prop><D:getetag/></D:prop>`
	if data != "" {
		prop = `<D:prop><C:calendar-data>` + data + `</C:calendar-data></D:prop>`
	}
	return []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + prop + `<C:filter>` + filter + `</C:filter>` + timezoneXML + `</C:calendar-query>`)
}

func strictTimeRangeExpected(fixture *strictTimeRangeFixture, spec *strictTimeRangeSpec, probe strictTimeRangeProbe, mode strictTimeRangeReportMode) []string {
	var want []string
	for _, variant := range fixture.variants {
		floating := variant == "floating" || variant == "date"
		if spec.resources == nil {
			matched := probe.want
			switch mode {
			case strictTimeRangeSameZoneReport:
				if floating {
					matched = probe.floatingSame
				}
			case strictTimeRangeShiftedZoneReport:
				if floating {
					matched = probe.want
				} else {
					matched = probe.shifted
				}
			}
			if matched {
				want = append(want, fixture.paths[strictTimeRangeKey(variant, "")])
			}
			continue
		}
		matches := probe.matches
		switch mode {
		case strictTimeRangeSameZoneReport:
			if floating {
				matches = probe.floatingMatches
			}
		case strictTimeRangeShiftedZoneReport:
			if !floating {
				matches = probe.shiftedMatches
			}
		}
		for _, suffix := range matches {
			want = append(want, fixture.paths[strictTimeRangeKey(variant, suffix)])
		}
	}
	sort.Strings(want)
	return want
}

func strictTimeRangeExpectedData(fixture *strictTimeRangeFixture, probe strictTimeRangeDataProbe) []string {
	var want []string
	for _, variant := range fixture.variants {
		for _, suffix := range probe.want {
			want = append(want, fixture.paths[strictTimeRangeKey(variant, suffix)])
		}
	}
	sort.Strings(want)
	return want
}

func strictTimeRangeReport(ctx context.Context, t *harness.T, fixture *strictTimeRangeFixture, label string, body []byte, want []string) (map[string]*strictXMLNode, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "REPORT", strings.TrimPrefix(fixture.calendar, "/"), body, map[string]string{"Depth": "1"})
	if err != nil {
		return nil, err
	}
	if response.Status >= 300 && response.Status < 400 {
		return nil, strictTimeRangeRedirectSkip(t, response, label+" REPORT")
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("%s: REPORT returned HTTP %d, want 207", label, response.Status)
	}
	if err := strictTimeRangeValidateHrefs(t, response, label); err != nil {
		return nil, err
	}
	responses, valid, err := strictCalendarQueryResponseDocument(t, label, response.Body, want)
	if err != nil {
		return nil, err
	}
	if !valid {
		return nil, fmt.Errorf("%s: exact response href validation failed", label)
	}
	return responses, nil
}

func strictTimeRangeRunReports(ctx context.Context, t *harness.T, fixture *strictTimeRangeFixture, spec *strictTimeRangeSpec) error {
	requestTimezone := strictFilterTimezoneDocument(strictTimeRangeRequestZone, strictTimeRangeRequestOffset)
	for _, probe := range spec.probes {
		label := spec.name + "/" + probe.name
		body := strictTimeRangeQueryBody(strictTimeRangeFilter(spec, probe.start, probe.end), "", "")
		if _, err := strictTimeRangeReport(ctx, t, fixture, label, body, strictTimeRangeExpected(fixture, spec, probe, strictTimeRangeDefaultReport)); err != nil {
			return err
		}
		if !probe.zone {
			continue
		}
		if !fixture.timezone {
			continue
		}
		body = strictTimeRangeQueryBody(strictTimeRangeFilter(spec, probe.start, probe.end), requestTimezone, "")
		if _, err := strictTimeRangeReport(ctx, t, fixture, label+"/request-zone-same", body, strictTimeRangeExpected(fixture, spec, probe, strictTimeRangeSameZoneReport)); err != nil {
			return err
		}
		start := probe.start.Add(strictTimeRangeZoneShift)
		end := probe.end.Add(strictTimeRangeZoneShift)
		body = strictTimeRangeQueryBody(strictTimeRangeFilter(spec, start, end), requestTimezone, "")
		if _, err := strictTimeRangeReport(ctx, t, fixture, label+"/request-zone-shifted", body, strictTimeRangeExpected(fixture, spec, probe, strictTimeRangeShiftedZoneReport)); err != nil {
			return err
		}
	}
	for _, probe := range spec.data {
		filter := strictTimeRangeFilterWithoutTime(spec)
		if probe.bounded {
			filter = strictTimeRangeFilter(spec, probe.start, probe.end)
		}
		start := probe.start.Format("20060102T150405Z")
		end := probe.end.Format("20060102T150405Z")
		element := "expand"
		if probe.kind == strictTimeRangeLimitData {
			element = "limit-recurrence-set"
		}
		data := `<C:` + element + ` start="` + start + `" end="` + end + `"/>`
		label := spec.name + "/" + probe.name
		responses, err := strictTimeRangeReport(ctx, t, fixture, label, strictTimeRangeQueryBody(filter, "", data), strictTimeRangeExpectedData(fixture, probe))
		if err != nil {
			return err
		}
		if probe.verify != nil {
			probe.verify(t, label, responses, fixture)
		}
	}
	return nil
}

func strictTimeRangeCleanup(ctx context.Context, t *harness.T, fixture *strictTimeRangeFixture, home string, baseline map[string]string, label string) error {
	paths := append([]string(nil), fixture.resources...)
	paths = append(paths, fixture.calendar)
	var first error
	for pass := 0; pass < 2; pass++ {
		for index := len(paths) - 1; index >= 0; index-- {
			if err := strictSharingDeleteVerified(ctx, t.Client, paths[index], fmt.Sprintf("%s cleanup pass %d %s", label, pass+1, paths[index])); err != nil && first == nil {
				first = err
			}
		}
	}
	after, err := strictTimeRangeSnapshot(ctx, t, home, label+" final home")
	if err != nil && first == nil {
		first = fmt.Errorf("%s final home baseline unavailable: %v", label, err)
	} else if err == nil {
		if compareErr := strictTimeRangeCompareSnapshot(baseline, after, label+" original home"); compareErr != nil && first == nil {
			first = compareErr
		}
	}
	return first
}

func strictTimeRangeRunSpec(ctx context.Context, t *harness.T, spec *strictTimeRangeSpec, home string, baseline map[string]string) (ran bool, result error) {
	fixture := &strictTimeRangeFixture{
		calendar: t.Fixtures.HomePath(home, "strict-time-range-"+spec.name),
		paths:    map[string]string{},
		uids:     map[string]string{},
	}
	t.Fixtures.Track(fixture.calendar)
	cleanupAttempted := false
	defer func() {
		if cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := strictTimeRangeCleanup(cleanupCtx, t, fixture, home, baseline, spec.name); err != nil {
			if result == nil || errors.Is(result, harness.ErrNotApplicable) {
				result = err
			} else {
				result = fmt.Errorf("%v; cleanup: %v", result, err)
			}
		}
	}()
	timezone, err := strictTimeRangeCreateCalendar(ctx, t, fixture, spec, home, baseline)
	if err != nil {
		return false, err
	}
	fixture.timezone = timezone
	if err := strictTimeRangeSetupResources(ctx, t, fixture, spec, home); err != nil {
		return false, err
	}
	if len(fixture.variants) == 0 {
		return false, nil
	}
	if err := strictTimeRangeRunReports(ctx, t, fixture, spec); err != nil {
		return false, err
	}
	ran = true
	cleanupAttempted = true
	if err := strictTimeRangeCleanup(ctx, t, fixture, home, baseline, spec.name); err != nil {
		return ran, err
	}
	return ran, nil
}

func strictRunTimeRangeComponentMatrix(ctx context.Context, t *harness.T) error {
	home, err := strictPrincipalSearchResolve(t.Client, t.Feats.CalendarHome)
	if err != nil {
		return err
	}
	baseline, err := strictTimeRangeSnapshot(ctx, t, home, "19d.26 original home")
	if err != nil {
		return err
	}
	ranAny := false
	skips := 0
	for _, spec := range strictTimeRangeSpecs() {
		ran, err := strictTimeRangeRunSpec(ctx, t, spec, home, baseline)
		if err != nil {
			if errors.Is(err, harness.ErrNotApplicable) {
				t.Notef("19d.26 %s skipped: %v", spec.name, err)
				skips++
				continue
			}
			return err
		}
		ranAny = ranAny || ran
	}
	after, err := strictTimeRangeSnapshot(ctx, t, home, "19d.26 final home")
	if err != nil {
		return fmt.Errorf("19d.26 final home baseline unavailable: %v", err)
	}
	if err := strictTimeRangeCompareSnapshot(baseline, after, "19d.26 original home"); err != nil {
		return err
	}
	if !ranAny {
		return harness.NotApplicablef("19d.26 no time-range profile could be executed (%d setup skips)", skips)
	}
	return nil
}

func strictTimeRangeComponentMatrixCase() harness.Case {
	return harness.Case{
		ID: "19d.26-time-range-component-matrix", Group: "strict-filters", Kind: harness.Positive,
		Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
		Run: strictRunTimeRangeComponentMatrix,
	}
}
