package groups

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

func strictTimezoneComponent(tzid string) string {
	id := ""
	if tzid != "" {
		id = "TZID:" + tzid + "\r\n"
	}
	return "BEGIN:VTIMEZONE\r\n" + id +
		"BEGIN:STANDARD\r\nDTSTART:19701101T020000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nTZNAME:Test & Zone\r\nEND:STANDARD\r\nEND:VTIMEZONE\r\n"
}

func strictTimezoneDocument(components ...string) string {
	return "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" + strings.Join(components, "") + "END:VCALENDAR\r\n"
}

func strictValidCalendarTimezone() string {
	return strictTimezoneDocument(strictTimezoneComponent("TestZone"))
}

func strictInvalidCalendarTimezones() []struct {
	name  string
	value string
} {
	return []struct {
		name  string
		value string
	}{
		{name: "empty property", value: ""},
		{name: "not iCalendar", value: "not an iCalendar object"},
		{name: "missing VTIMEZONE", value: strictTimezoneDocument()},
		{name: "multiple VTIMEZONE components", value: strictTimezoneDocument(strictTimezoneComponent("FirstZone"), strictTimezoneComponent("SecondZone"))},
		{name: "missing TZID", value: strictTimezoneDocument(strictTimezoneComponent(""))},
	}
}

func strictCalendarTimezoneProperty(value string) string {
	return `<C:calendar-timezone xmlns:C="urn:ietf:params:xml:ns:caldav">` + xmlEsc(value) + `</C:calendar-timezone>`
}

func strictReadCalendarProperty(ctx context.Context, t *harness.T, path, space, local string) (string, bool, error) {
	response, err := strictReportPropfind(ctx, t, path, false, `<C:`+local+` xmlns:C="`+space+`"/>`)
	if err != nil {
		return "", false, err
	}
	if property := strictXMLProperty(response, space, local, 200); property != nil {
		return strictXMLText(property), true, nil
	}
	if strictXMLProperty(response, space, local, 404) != nil {
		return "", false, nil
	}
	return "", false, fmt.Errorf("PROPFIND %s lacks a propstat for {%s}%s", path, space, local)
}

func strictWriteCalendarTimezone(ctx context.Context, t *harness.T, path, value string) (*client.Response, error) {
	return t.Fixtures.Request(ctx, "PROPPATCH", path, dav.PropPatchSetBody(strictCalendarTimezoneProperty(value)), nil)
}

func strictTimezoneSemanticEqual(a, b string) bool {
	normalize := func(value string) []string {
		var lines []string
		for _, line := range ical.Unfold(value) {
			line = strings.TrimSpace(line)
			if line != "" {
				lines = append(lines, line)
			}
		}
		sort.Strings(lines)
		return lines
	}
	left := normalize(a)
	right := normalize(b)
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func strictExpectTimezonePatchSuccess(t *harness.T, label, path string, resp *client.Response) error {
	if resp.Status != 207 {
		return fmt.Errorf("%s returned HTTP %d, want 207", label, resp.Status)
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return err
	}
	response := strictResponse(t, ms, path, label)
	strictExpectPropstat(t, label, response, caldavNamespace, "calendar-timezone", 200)
	return nil
}

func strictExpectInvalidTimezoneProppatch(t *harness.T, label, path string, resp *client.Response) {
	if !strictExpectStatus(t, label, resp, 207) {
		return
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return
	}
	response := strictResponse(t, ms, path, label)
	propstat := strictPropstat(response, caldavNamespace, "calendar-timezone")
	if propstat == nil {
		t.Errorf("%s: missing calendar-timezone propstat", label)
		return
	}
	code, err := dav.StatusCode(propstat.Status)
	if err != nil || code != 403 && code != 409 {
		t.Errorf("%s: calendar-timezone propstat = %q, want 403 or 409", label, propstat.Status)
	}
	strictExpectNo200Propstats(t, label, response)
	strictExpectXMLElement(t, label, resp.Body, caldavNamespace, "valid-calendar-data")
}

func strictCalendarTimezoneAllpropNote(ctx context.Context, t *harness.T, path string) error {
	response, err := strictReportPropfind(ctx, t, path, true)
	if err != nil {
		return err
	}
	if strictXMLProperty(response, caldavNamespace, "calendar-timezone", 200) != nil {
		t.Notef("SHOULD NOT: calendar-timezone was returned by DAV:allprop")
	}
	return nil
}

func strictMKCALENDARRequired(f *discovery.Features) bool {
	return calRequired(f) && f.Allow["MKCALENDAR"]
}

func strictMKCALENDARTimezoneBody(value string) []byte {
	return []byte(`<?xml version="1.0"?><C:mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype><D:displayname>strict-timezone-mkcalendar</D:displayname>` + strictCalendarTimezoneProperty(value) + `</D:prop></D:set></C:mkcalendar>`)
}

func strictCalendarResourceExists(ctx context.Context, t *harness.T, path string) (bool, error) {
	resp, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return false, err
	}
	if resp.Status == 404 {
		return false, nil
	}
	if resp.Status != 207 {
		return false, fmt.Errorf("PROPFIND %s returned HTTP %d", path, resp.Status)
	}
	return true, nil
}

func strictExpectMKCALENDARError(t *harness.T, label, path string, resp *client.Response) {
	strictExpectNoCache(t, label, resp)
	switch resp.Status {
	case 207:
		root, err := strictParseXML(resp.Body)
		if err != nil {
			t.Errorf("%s: malformed MKCALENDAR error XML: %v", label, err)
			return
		}
		response := strictXMLResponse(root, path)
		if response == nil {
			t.Errorf("%s: error multistatus missing %s", label, path)
			return
		}
		found := false
		for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
			status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
			code, statusErr := dav.StatusCode(status)
			if statusErr == nil && code >= 200 && code < 300 {
				t.Errorf("%s: atomic MKCALENDAR failure contains successful propstat %d", label, code)
			}
			prop := strictXMLFirst(propstat, davNamespace, "prop")
			if strictXMLFirst(prop, caldavNamespace, "calendar-timezone") == nil {
				if statusErr == nil && code != 424 {
					t.Notef("%s: dependent propstat used HTTP %d instead of 424", label, code)
				}
				continue
			}
			found = true
			if statusErr != nil || code != 403 && code != 409 {
				t.Errorf("%s: calendar-timezone propstat = %q, want 403 or 409", label, status)
			}
		}
		if !found {
			t.Errorf("%s: missing calendar-timezone propstat", label)
		}
		strictExpectXMLElement(t, label, resp.Body, caldavNamespace, "valid-calendar-data")
	case 403, 409:
		strictExpectErrorIn(t, label, resp, caldavNamespace, "valid-calendar-data", resp.Status)
	default:
		t.Errorf("%s: status %d, want 207 property failure or high-level 403/409", label, resp.Status)
	}
}

func strictExpectCalendarCreationProperties(ctx context.Context, t *harness.T, label, path, timezone string) error {
	exists, err := strictCalendarCollectionExists(ctx, t, label+" resource", path)
	if err != nil {
		return err
	}
	if !exists {
		t.Errorf("%s: calendar collection was not created", label)
		return nil
	}
	storedTimezone, present, err := strictReadCalendarProperty(ctx, t, path, caldavNamespace, "calendar-timezone")
	if err != nil {
		return err
	}
	if !present || !strictTimezoneSemanticEqual(storedTimezone, timezone) {
		t.Errorf("%s: stored timezone differs from the submitted valid value", label)
	}
	displayname, present, err := strictReadCalendarProperty(ctx, t, path, davNamespace, "displayname")
	if err != nil {
		return err
	}
	if !present || displayname != "strict-timezone-mkcalendar" {
		t.Errorf("%s: displayname = %q, want strict-timezone-mkcalendar", label, displayname)
	}
	return nil
}

func strictExpectMKCALENDARSuccess(ctx context.Context, t *harness.T, label, path, timezone string, resp *client.Response) error {
	strictNoteStatus(t, label, resp)
	if resp.Status < 200 || resp.Status >= 300 {
		t.Errorf("%s: status %d, want a successful 2xx", label, resp.Status)
		return nil
	}
	strictExpectNoCache(t, label, resp)
	if strings.TrimSpace(string(resp.Body)) != "" {
		root, err := strictParseXML(resp.Body)
		if err != nil {
			t.Errorf("%s: malformed success body: %v", label, err)
		} else if root == nil || root.Name.Space != caldavNamespace || root.Name.Local != "mkcalendar-response" {
			t.Errorf("%s: success body root is not CALDAV:mkcalendar-response", label)
		}
	}
	return strictExpectCalendarCreationProperties(ctx, t, label, path, timezone)
}

func strictExpectExtendedMKCOLSuccess(ctx context.Context, t *harness.T, label, path, timezone string, resp *client.Response) error {
	strictNoteStatus(t, label, resp)
	if resp.Status != 201 {
		t.Errorf("%s: status %d, want standard MKCOL 201", label, resp.Status)
		return nil
	}
	if strings.TrimSpace(string(resp.Body)) != "" {
		root, err := strictParseXML(resp.Body)
		if err != nil {
			t.Errorf("%s: malformed success body: %v", label, err)
		} else if root == nil || root.Name.Space != davNamespace || root.Name.Local != "mkcol-response" {
			t.Errorf("%s: success body root is not DAV:mkcol-response", label)
		}
	}
	return strictExpectCalendarCreationProperties(ctx, t, label, path, timezone)
}

func strictExpectCreationOrder(ctx context.Context, t *harness.T, label, path string) error {
	after, present, err := strictReadCalendarProperty(ctx, t, path, testNamespace, "after")
	if err != nil {
		return err
	}
	if !present || after != "dependent" {
		t.Errorf("%s: dependent property = %q, want dependent", label, after)
	}
	order, present, err := strictReadCalendarProperty(ctx, t, path, testNamespace, "order")
	if err != nil {
		return err
	}
	if !present || order != "second" {
		t.Errorf("%s: ordered property = %q, want second", label, order)
	}
	return nil
}

func strictCalendarCreationPropertiesXML() string {
	return `<D:resourcetype><D:collection/><C:calendar/></D:resourcetype><D:displayname>strict-timezone-mkcalendar</D:displayname>` + strictCalendarTimezoneProperty(strictValidCalendarTimezone())
}

func strictMKCALENDARCreationBody() []byte {
	return []byte(`<?xml version="1.0"?><C:mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop>` + strictCalendarCreationPropertiesXML() + `</D:prop></D:set></C:mkcalendar>`)
}

func strictExtendedMKCOLCreationBody() []byte {
	return []byte(`<?xml version="1.0"?><D:mkcol xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop>` + strictCalendarCreationPropertiesXML() + `</D:prop></D:set></D:mkcol>`)
}

func strictCalendarOrderPropertiesXML(orders ...string) string {
	property := strictCalendarCreationPropertiesXML() + `<X:after>dependent</X:after>`
	for _, order := range orders {
		property += `<X:order>` + xmlEsc(order) + `</X:order>`
	}
	return property
}

func strictMKCALENDAROrderBody() []byte {
	return []byte(`<?xml version="1.0"?><C:mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:X="urn:caldavtest:test"><D:set><D:prop>` + strictCalendarOrderPropertiesXML("first", "second") + `</D:prop></D:set></C:mkcalendar>`)
}

func strictExtendedMKCOLOrderBody() []byte {
	return []byte(`<?xml version="1.0"?><D:mkcol xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:X="urn:caldavtest:test"><D:set><D:prop>` + strictCalendarOrderPropertiesXML("first") + `</D:prop></D:set><D:set><D:prop><X:order>second</X:order></D:prop></D:set></D:mkcol>`)
}

func strictOptionalCreationRefused(t *harness.T, label string, resp *client.Response) bool {
	if strictDeadPropertyRefusal(resp.Status, true) {
		t.Skipf("%s: optional dead-property creation refused with HTTP %d; arbitrary dead properties are a SHOULD in RFC 4918 section 9.2", label, resp.Status)
		return true
	}
	if resp.Status != http.StatusMultiStatus {
		return false
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed optional creation response: %v", label, err)
		return true
	}
	if root == nil {
		t.Errorf("%s: empty optional creation response", label)
		return true
	}
	var propstats []*strictXMLNode
	var collect func(*strictXMLNode)
	collect = func(node *strictXMLNode) {
		if node.Name.Space == davNamespace && node.Name.Local == "propstat" {
			propstats = append(propstats, node)
		}
		for _, child := range node.Children {
			collect(child)
		}
	}
	collect(root)
	optionalFailure := false
	mandatoryFailure := false
	success := false
	malformed := false
	for _, propstat := range propstats {
		code, statusErr := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if statusErr != nil {
			t.Errorf("%s: invalid optional creation propstat status: %v", label, statusErr)
			malformed = true
			continue
		}
		if code >= 200 && code < 300 {
			success = true
		}
		switch code {
		case http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusNotImplemented:
		default:
			continue
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		if prop == nil {
			t.Errorf("%s: optional creation propstat has no DAV:prop", label)
			malformed = true
			continue
		}
		for _, property := range prop.Children {
			if property.Name.Space == testNamespace {
				optionalFailure = true
			} else {
				mandatoryFailure = true
			}
		}
	}
	if malformed {
		return true
	}
	if success {
		t.Errorf("%s: atomic optional creation failure contains a successful propstat", label)
		return true
	}
	if optionalFailure && !mandatoryFailure {
		t.Skipf("%s: optional dead-property creation refused by its propstat; arbitrary dead properties are a SHOULD in RFC 4918 section 9.2", label)
		return true
	}
	return false
}

func strictRunOptionalCreationProfile(ctx context.Context, t *harness.T, label, path, method string, body []byte) error {
	t.Fixtures.Track(path)
	resp, err := t.Fixtures.Request(ctx, method, path, body, nil)
	if err != nil {
		return err
	}
	if strictOptionalCreationRefused(t, label, resp) {
		return nil
	}
	if method == "MKCALENDAR" {
		if err := strictExpectMKCALENDARSuccess(ctx, t, label, path, strictValidCalendarTimezone(), resp); err != nil {
			return err
		}
	} else if err := strictExpectExtendedMKCOLSuccess(ctx, t, label, path, strictValidCalendarTimezone(), resp); err != nil {
		return err
	}
	return strictExpectCreationOrder(ctx, t, label+" document order", path)
}

func registerStrictTimezone(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-timezone",
		Cases: []harness.Case{
			{
				ID: "19d.7-invalid-calendar-timezone-proppatch", Group: "strict-timezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					collection := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-timezone-proppatch"), "/")
					if err := t.Fixtures.MKCALENDAR(ctx, collection, "strict-timezone-proppatch", "VEVENT"); err != nil {
						return err
					}
					resp, err := strictWriteCalendarTimezone(ctx, t, collection, strictValidCalendarTimezone())
					if err != nil {
						return err
					}
					if err := strictExpectTimezonePatchSuccess(t, "set valid calendar-timezone", collection, resp); err != nil {
						return err
					}
					baseline, present, err := strictReadCalendarProperty(ctx, t, collection, caldavNamespace, "calendar-timezone")
					if err != nil {
						return err
					}
					if !present {
						t.Errorf("valid calendar-timezone was not stored after successful PROPPATCH")
						return nil
					}
					if !strictTimezoneSemanticEqual(baseline, strictValidCalendarTimezone()) {
						t.Errorf("valid calendar-timezone changed semantically during PROPPATCH round-trip")
					}
					if err := strictCalendarTimezoneAllpropNote(ctx, t, collection); err != nil {
						return err
					}
					for _, probe := range strictInvalidCalendarTimezones() {
						label := "invalid calendar-timezone " + probe.name
						before, beforePresent, err := strictReadCalendarProperty(ctx, t, collection, caldavNamespace, "calendar-timezone")
						if err != nil {
							return err
						}
						resp, err := strictWriteCalendarTimezone(ctx, t, collection, probe.value)
						if err != nil {
							return err
						}
						strictExpectInvalidTimezoneProppatch(t, label, collection, resp)
						after, afterPresent, err := strictReadCalendarProperty(ctx, t, collection, caldavNamespace, "calendar-timezone")
						if err != nil {
							return err
						}
						if beforePresent != afterPresent || beforePresent && !strictTimezoneSemanticEqual(before, after) {
							t.Errorf("%s: previous timezone changed after rejected PROPPATCH", label)
						}
						if !strictTimezoneSemanticEqual(after, baseline) {
							t.Errorf("%s: stored timezone differs from the valid baseline", label)
						}
					}
					return nil
				},
			},
			{
				ID: "19d.7a-invalid-calendar-timezone-mkcalendar", Group: "strict-timezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictMKCALENDARRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					validPath := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-timezone-mkcalendar-valid"), "/")
					t.Fixtures.Track(validPath)
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", validPath, strictMKCALENDARTimezoneBody(strictValidCalendarTimezone()), nil)
					if err != nil {
						return err
					}
					if err := strictExpectMKCALENDARSuccess(ctx, t, "valid MKCALENDAR control", validPath, strictValidCalendarTimezone(), resp); err != nil {
						return err
					}
					for i, probe := range strictInvalidCalendarTimezones() {
						path := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, fmt.Sprintf("strict-timezone-mkcalendar-%d", i)), "/")
						t.Fixtures.Track(path)
						label := "invalid MKCALENDAR timezone " + probe.name
						resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", path, strictMKCALENDARTimezoneBody(probe.value), nil)
						if err != nil {
							return err
						}
						strictExpectMKCALENDARError(t, label, path, resp)
						exists, err := strictCalendarResourceExists(ctx, t, path)
						if err != nil {
							return err
						}
						if exists {
							t.Errorf("%s: calendar or partial properties remain after failed MKCALENDAR", label)
						}
					}
					return nil
				},
			},
			{
				ID: "19d.7b-mkcalendar-extended-mkcol-creation", Group: "strict-timezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictMKCALENDARRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					mainPath := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-timezone-creation-main"), "/")
					t.Fixtures.Track(mainPath)
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", mainPath, strictMKCALENDARCreationBody(), nil)
					if err != nil {
						return err
					}
					if err := strictExpectMKCALENDARSuccess(ctx, t, "MKCALENDAR creation", mainPath, strictValidCalendarTimezone(), resp); err != nil {
						return err
					}
					if !t.Feats.DAVTokens["extended-mkcol"] {
						t.Notef("extended MKCOL not advertised; alternative skipped")
						return nil
					}
					extendedPath := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-timezone-creation-extended"), "/")
					t.Fixtures.Track(extendedPath)
					resp, err = t.Fixtures.Request(ctx, "MKCOL", extendedPath, strictExtendedMKCOLCreationBody(), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
					if err != nil {
						return err
					}
					if cache := strings.TrimSpace(resp.Headers.Get("Cache-Control")); cache != "" {
						t.Notef("extended MKCOL Cache-Control = %q", cache)
					} else {
						t.Notef("extended MKCOL omitted Cache-Control; RFC 5689 does not require no-cache")
					}
					if err := strictExpectExtendedMKCOLSuccess(ctx, t, "extended MKCOL creation", extendedPath, strictValidCalendarTimezone(), resp); err != nil {
						return err
					}
					return nil
				},
			},
			{
				ID: "19d.7c-dead-property-creation-order", Group: "strict-timezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictMKCALENDARRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					mainPath := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-timezone-order-main"), "/")
					if err := strictRunOptionalCreationProfile(ctx, t, "MKCALENDAR dead-property creation", mainPath, "MKCALENDAR", strictMKCALENDAROrderBody()); err != nil {
						return err
					}
					if !t.Feats.DAVTokens["extended-mkcol"] {
						t.Notef("extended MKCOL not advertised; optional alternative skipped")
						return nil
					}
					extendedPath := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-timezone-order-extended"), "/")
					return strictRunOptionalCreationProfile(ctx, t, "extended MKCOL dead-property creation", extendedPath, "MKCOL", strictExtendedMKCOLOrderBody())
				},
			},
		},
	})
}
