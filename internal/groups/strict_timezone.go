package groups

import (
	"context"
	"fmt"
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
		},
	})
}
