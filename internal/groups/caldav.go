package groups

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
	"caldavtest/internal/testdata"
)

func icalEvent(uid, dtstart, dtend, summary string) []byte {
	parse := func(s string) time.Time {
		tm, err := time.Parse("20060102T150405Z", s)
		if err != nil {
			return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		return tm
	}
	return ical.EventAt(uid, parse(dtstart), parse(dtend), summary, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
}

func calRequired(f *discovery.Features) bool {
	return f.HasCalendar && f.CalendarHome != ""
}

func mkCal(ctx context.Context, t *harness.T, name string, comps ...string) string {
	path := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, name), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, path, name, comps...); err != nil {
		panic(err)
	}
	return path
}

// registerCalDAV wires roadmap section 5 (CalDAV core, RFC 4791). Cases are
// added one roadmap test at a time.
func registerCalDAV(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "caldav-core",
		Cases: []harness.Case{
			{
				ID: "5.1-propfind-home-lists-calendars", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-1", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(t.Feats.CalendarHome, "/"), "1", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectResourcetype(ms, "/"+cal, "calendar")
					return nil
				},
			},
			{
				ID: "5.2-mkcalendar-creates", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "cal-5-2"), "/")
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", cal, dav.MkcalendarBody("cal-5-2", "VEVENT", "VTODO"), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 201)
					t.Fixtures.Track(cal)
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						"<D:resourcetype/>", `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectResourcetype(ms, "/"+cal, "calendar")
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "supported-calendar-component-set") {
						t.Errorf("supported-calendar-component-set missing")
					}
					return nil
				},
			},
			{
				ID: "5.3-mkcalendar-invalid-xml-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					home := strings.TrimPrefix(t.Feats.CalendarHome, "/")
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<?xml version="1.0"?><mkcalendar xmlns:D="DAV:"><set><prop><D:resourcetype/></set></mkcalendar>`),
						[]byte(`<mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><set><prop><D:resourcetype><D:collection/><C:calendar/></D:resourcetype></prop></set></mkcalendar`),
					} {
						path := home + "/bad-5-3-" + strconv.Itoa(i)
						t.Fixtures.Track(path)
						before, err := strictLegacyCaptureState(ctx, t, home, "1")
						if err != nil {
							return err
						}
						resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", path, body, nil)
						if err != nil {
							return err
						}
						after, err := strictLegacyCaptureState(ctx, t, home, "1")
						if err != nil {
							return err
						}
						label := fmt.Sprintf("MKCALENDAR malformed XML variant %d", i)
						strictLegacyCheckState(t, label, before, after)
						strictExpectStatus(t, label, resp, 400)
						if err := strictLegacyAbsent(ctx, t, label, path); err != nil {
							return err
						}
					}
					return nil
				},
			},
			{
				ID: "5.4-mkcalendar-wrong-parent", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					home := strings.TrimPrefix(t.Feats.CalendarHome, "/")
					plain := home + "/" + t.Fixtures.Path("plain-5-4")
					if err := t.Fixtures.MKCOL(ctx, plain); err != nil {
						return err
					}
					path := plain + "/cal"
					t.Fixtures.Track(path)
					before, err := strictLegacyCaptureState(ctx, t, plain, "1")
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", path, dav.MkcalendarBody("x", "VEVENT"), nil)
					if err != nil {
						return err
					}
					after, err := strictLegacyCaptureState(ctx, t, plain, "1")
					if err != nil {
						return err
					}
					if resp.Status == 201 {
						ms, _, err := t.Fixtures.Propfind(ctx, path, "0", false, "<D:resourcetype/>")
						if err != nil {
							return err
						}
						t.ExpectResourcetype(ms, "/"+path, "calendar")
						return nil
					}
					strictLegacyCheckState(t, "MKCALENDAR location refusal", before, after)
					strictExpectErrorIn(t, "MKCALENDAR location refusal", resp, caldavNamespace, "calendar-collection-location-ok", 403, 409)
					return strictLegacyAbsent(ctx, t, "MKCALENDAR location refusal", path)
				},
			},
			{
				ID: "5.5-mkcalendar-existing-405", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-5", "VEVENT")
					before, err := strictLegacyCaptureState(ctx, t, cal, "1")
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", cal, dav.MkcalendarBody("again", "VEVENT"), nil)
					if err != nil {
						return err
					}
					after, err := strictLegacyCaptureState(ctx, t, cal, "1")
					if err != nil {
						return err
					}
					strictLegacyCheckState(t, "MKCALENDAR on existing calendar", before, after)
					strictExpectErrorIn(t, "MKCALENDAR on existing calendar", resp, davNamespace, "resource-must-be-null", 403, 409)
					return nil
				},
			},
			{
				ID: "5.6-supported-calendar-data", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-6", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						`<C:supported-calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + cal)
					ps := strictPropstat(r, caldavNamespace, "supported-calendar-data", 200)
					if ps == nil {
						return nil
					}
					if !strings.Contains(ps.Prop.InnerXML, "text/calendar") {
						t.Errorf("supported-calendar-data does not list text/calendar")
					}
					return nil
				},
			},
			{
				ID: "5.7-component-set-has-vevent", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-7", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						`<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil {
						t.Errorf("no prop for /%s", cal)
						return nil
					}
					found := false
					for _, c := range r.Prop().SupportedCalendarComponentSet.Comps {
						if strings.EqualFold(c.Name, "VEVENT") {
							found = true
						}
					}
					if !found && !strings.Contains(r.Prop().InnerXML, "VEVENT") {
						t.Errorf("supported-calendar-component-set lacks VEVENT")
					}
					return nil
				},
			},
			{
				ID: "5.7a-calendar-user-address-set", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					principal := t.Feats.CurrentPrincipal
					if principal == "" {
						principal = "/"
					}
					resp, err := t.Client.Do(ctx, propfindReq(principal, "0", propfindProps(
						`<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)))
					if err != nil {
						return err
					}
					ms := t.ExpectMultistatus(resp)
					if ms == nil {
						return nil
					}
					var hrefs []string
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if strings.Contains(ps.Status, "200") {
								hrefs = append(hrefs, ps.Prop.CalendarUserAddressSet.Hrefs...)
							}
						}
					}
					if len(hrefs) == 0 {
						t.Errorf("calendar-user-address-set has no hrefs")
						return nil
					}
					for _, href := range hrefs {
						if !strictValidCalAddressURI(href) {
							t.Errorf("calendar-user-address-set href %q is not an absolute URI (RFC 5545 §3.3.3 CAL-ADDRESS)", href)
						}
					}
					return nil
				},
			},
			{
				ID: "5.7b-mkcalendar-sets-props", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "cal-5-7b"), "/")
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", cal, dav.MkcalendarBody("cal-5-7b-name", "VEVENT", "VTODO"), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 201)
					t.Fixtures.Track(cal)
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						"<D:displayname/>", `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil {
						t.Errorf("no prop for /%s", cal)
						return nil
					}
					if strings.TrimSpace(r.Prop().Displayname) != "cal-5-7b-name" {
						t.Errorf("displayname = %q, want cal-5-7b-name", r.Prop().Displayname)
					}
					inner := r.Prop().InnerXML
					if !strings.Contains(inner, "VEVENT") || !strings.Contains(inner, "VTODO") {
						t.Errorf("component set missing VEVENT/VTODO")
					}
					return nil
				},
			},
			{
				ID: "5.7c-mkcalendar-unsupported-comp", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					home := strings.TrimPrefix(t.Feats.CalendarHome, "/")
					cal := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "cal-5-7c"), "/")
					t.Fixtures.Track(cal)
					before, err := strictLegacyCaptureState(ctx, t, home, "1")
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", cal, dav.MkcalendarBody("x", "VJOURNAL", "VFREEBUSY"), nil)
					if err != nil {
						return err
					}
					after, err := strictLegacyCaptureState(ctx, t, home, "1")
					if err != nil {
						return err
					}
					if resp.Status == 201 {
						ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
						if err != nil {
							return err
						}
						r := ms.FindHrefSuffix("/" + cal)
						if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "VJOURNAL") || !strings.Contains(r.Prop().InnerXML, "VFREEBUSY") {
							t.Errorf("accepted MKCALENDAR did not preserve VJOURNAL and VFREEBUSY support")
						}
						return nil
					}
					strictLegacyCheckState(t, "MKCALENDAR component-set refusal", before, after)
					switch resp.Status {
					case 207:
						response := strictLegacyResponse(t, "MKCALENDAR component-set refusal", cal, resp)
						if response != nil {
							propstat := strictPropstat(response, caldavNamespace, "supported-calendar-component-set", 403, 409)
							if propstat == nil {
								t.Errorf("MKCALENDAR component-set refusal lacks a 403/409 supported-calendar-component-set propstat")
							}
							strictExpectNo200Propstats(t, "MKCALENDAR component-set refusal", response)
						}
					case 403, 409, 415:
						strictNoteStatus(t, "MKCALENDAR component-set refusal", resp)
					default:
						t.Errorf("MKCALENDAR component-set refusal returned HTTP %d, want 201, 207, 403, 409, or 415", resp.Status)
					}
					return strictLegacyAbsent(ctx, t, "MKCALENDAR component-set refusal", cal)
				},
			},
			{
				ID: "5.8-calendar-timezone", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-8", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						`<C:calendar-timezone xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil {
						return nil
					}
					if strings.Contains(r.Prop().InnerXML, "VTIMEZONE") {
						return nil
					}
					for _, ps := range r.Propstats {
						if strings.Contains(ps.Status, "404") {
							return nil
						}
					}
					t.Errorf("calendar-timezone neither VTIMEZONE nor 404 propstat")
					return nil
				},
			},
			{
				ID: "5.9-limit-properties", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-9", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						`<C:min-date-time xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
						`<C:max-date-time xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
						"<D:max-resource-size/>",
						`<C:max-instances xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					if len(ms.Responses) == 0 {
						t.Errorf("empty multistatus")
					}
					return nil
				},
			},
			{
				ID: "5.10-put-text-plain-415", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-10", "VEVENT")
					return strictLegacyPutAbsent(ctx, t, "PUT text/plain calendar object", cal+"/x.txt", []byte("plain"), "text/plain", caldavNamespace, "supported-calendar-data", 403, 409)
				},
			},
			{
				ID: "5.11-put-valid-event-201", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-11", "VEVENT")
					obj := cal + "/event.ics"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, testdata.MustGet("ical/valid/event.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					t.Fixtures.Track(obj)
					t.ExpectHeaderPresent(resp.Headers, "ETag")
					return nil
				},
			},
			{
				ID: "5.14-get-object-exact-bytes", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-14", "VEVENT")
					obj := cal + "/event.ics"
					payload := testdata.MustGet("ical/valid/event.ics")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", payload); err != nil {
						return err
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					if !ical.EqualUnordered(get.Body, payload) {
						t.Errorf("GET body differs from PUT payload (content-line comparison)")
					}
					t.ExpectBodyContainsFolded(get.Body, "UID:valid-event-1@caldavtest.local")
					return nil
				},
			},
			{
				ID: "5.15-propfind-calendar-data", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-15", "VEVENT")
					obj := cal + "/event.ics"
					payload := testdata.MustGet("ical/valid/event.ics")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", payload); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false,
						`<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil {
						t.Errorf("no response for %s", obj)
						return nil
					}
					ps := strictPropstat(r, caldavNamespace, "calendar-data", 200)
					if ps == nil {
						return nil
					}
					if !strings.Contains(normalizeWS(ps.Prop.InnerXML), "UID:valid-event-1@caldavtest.local") {
						t.Errorf("calendar-data property missing UID")
					}
					return nil
				},
			},
			{
				ID: "5.16-propfind-calendar-data-bad-timerange", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-16", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					for i, cd := range []string{
						`<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"><C:time-range start="not-a-date" end="20270101T000000Z"/></C:calendar-data>`,
						`<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"><C:time-range start="20270101T000000Z" end="20260101T000000Z"/></C:calendar-data>`,
					} {
						before, err := strictLegacyCaptureState(ctx, t, obj, "0")
						if err != nil {
							return err
						}
						resp, err := t.Fixtures.Request(ctx, "PROPFIND", obj, propfindProps(cd), map[string]string{"Depth": "0"})
						if err != nil {
							return err
						}
						after, err := strictLegacyCaptureState(ctx, t, obj, "0")
						if err != nil {
							return err
						}
						label := fmt.Sprintf("PROPFIND calendar-data variant %d", i)
						strictLegacyCheckState(t, label, before, after)
						if resp.Status >= 400 && resp.Status < 500 {
							strictNoteStatus(t, label, resp)
							continue
						}
						response := strictLegacyResponse(t, label, obj, resp)
						if response != nil {
							if strictPropstat(response, caldavNamespace, "calendar-data", 404) == nil {
								t.Errorf("%s: calendar-data is REPORT-only and requires a 404 propstat", label)
							}
							if strictPropstat(response, caldavNamespace, "calendar-data", 200) != nil {
								t.Errorf("%s: PROPFIND returned calendar-data as a WebDAV property", label)
							}
						}
					}
					return nil
				},
			},
			{
				ID: "5.17-calendar-query-all-vevents", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-17", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(
						`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter>`))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || !strings.Contains(normalizeWS(r.Prop().InnerXML), "UID:valid-event-1@caldavtest.local") {
						t.Errorf("calendar-query response missing calendar-data for /%s", obj)
					}
					return nil
				},
			},
			{
				ID: "5.18-calendar-query-time-range", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-18", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryTimeRangeBody("20260601T100000Z", "20260601T110000Z"))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					ms2, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryTimeRangeBody("20260602T000000Z", "20260603T000000Z"))
					if err != nil {
						return err
					}
					if ms2.FindHrefSuffix("/"+obj) != nil {
						t.Errorf("time-range outside event returned the event")
					}
					return nil
				},
			},
			{
				ID: "5.23-calendar-multiget", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-23", "VEVENT")
					objs := []string{cal + "/a.ics", cal + "/b.ics"}
					for i, n := range []string{"a", "b"} {
						evt := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "valid-event-1", "mg-"+n)
						if err := t.Fixtures.PUT(ctx, objs[i], "text/calendar; charset=utf-8", []byte(evt)); err != nil {
							return err
						}
					}
					hrefs := []string{"/" + objs[0], "/" + objs[1]}
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.MultigetBody("calendar-data", hrefs))
					if err != nil {
						return err
					}
					for _, h := range hrefs {
						t.ExpectHref(ms, h)
					}
					return nil
				},
			},
			{
				ID: "5.24-multiget-non-calendar-href", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-24", "VEVENT")
					plain := davCol(t, "plain-5-24")
					if err := t.Fixtures.MKCOL(ctx, plain); err != nil {
						return err
					}
					if err := putText(ctx, t, plain+"/f.txt", "not a calendar object"); err != nil {
						return err
					}
					href := "/" + plain + "/f.txt"
					resp, err := strictLegacyReport(ctx, t, "multiget non-calendar href", cal, dav.MultigetBody("calendar-data", []string{href}), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					strictLegacyMultigetHrefError(t, "multiget non-calendar href", href, resp)
					return nil
				},
			},
			{
				ID: "5.25-multiget-empty-hrefs-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-25", "VEVENT")
					resp, err := strictLegacyReport(ctx, t, "empty calendar-multiget", cal, dav.MultigetBody("calendar-data", nil), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					strictLegacyExpectHTTPReportError(t, "empty calendar-multiget", resp, 400)
					return nil
				},
			},
			{
				ID: "5.26-free-busy-query", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-26", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					folded := normalizeWS(string(resp.Body))
					if !strings.Contains(folded, "BEGIN:VFREEBUSY") || !hasFreeBusyProp(folded) {
						t.Errorf("free-busy response missing VFREEBUSY/FREEBUSY")
					}
					return nil
				},
			},
			{
				ID: "5.27-free-busy-on-plain-collection", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					plain := davGenericCol(t, "plain-5-27")
					if err := t.Fixtures.MKCOL(ctx, plain); err != nil {
						return err
					}
					resp, err := strictLegacyReport(ctx, t, "free-busy-query on ordinary collection", plain, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), nil)
					if err != nil {
						return err
					}
					if err := strictLegacyOrdinaryReport(ctx, t, plain, "free-busy-query", resp); err != nil {
						return err
					}
					cal := mkCal(ctx, t, "cal-5-27", "VEVENT")
					obj := cal + "/event.ics"
					payload := icalEvent("fb-5-27@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "FB")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", payload); err != nil {
						return err
					}
					before, err := strictLegacyCaptureState(ctx, t, obj, "0")
					if err != nil {
						return err
					}
					onObj, err := t.Fixtures.Request(ctx, "REPORT", obj, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), nil)
					if err != nil {
						return err
					}
					after, err := strictLegacyCaptureState(ctx, t, obj, "0")
					if err != nil {
						return err
					}
					strictLegacyCheckState(t, "free-busy-query on calendar object", before, after)
					strictExpectStatus(t, "free-busy-query on calendar object", onObj, 403)
					stored, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "calendar object after free-busy rejection", stored, 200)
					if !ical.EqualUnordered(stored.Body, payload) {
						t.Errorf("free-busy rejection changed the calendar object")
					}
					return nil
				},
			},
			{
				ID: "5.28-unknown-report-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-28", "VEVENT")
					body := []byte(`<?xml version="1.0"?><X:bogus-report xmlns:X="urn:caldavtest:bogus"><D:prop xmlns:D="DAV:"><D:getetag/></D:prop></X:bogus-report>`)
					resp, err := strictLegacyReport(ctx, t, "unknown REPORT", cal, body, nil)
					if err != nil {
						return err
					}
					strictLegacyExpectReportError(t, "unknown REPORT", resp, davNamespace, "supported-report")
					return nil
				},
			},
			{
				ID: "5.29-report-malformed-xml-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-29", "VEVENT")
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><C:filter><C:comp-filter name="VCALENDAR"></calendar-query>`),
					} {
						label := fmt.Sprintf("malformed REPORT XML variant %d", i)
						resp, err := strictLegacyReport(ctx, t, label, cal, body, nil)
						if err != nil {
							return err
						}
						strictLegacyExpectHTTPReportError(t, label, resp, 400)
					}
					return nil
				},
			},
			{
				ID: "5.30-query-expand-recurrence", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30", "VEVENT")
					obj := cal + "/rec.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/recurring.ics")); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:expand start="20260601T000000Z" end="20260610T000000Z"/></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:time-range start="20260601T000000Z" end="20260610T000000Z"/></C:comp-filter></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					if n := strings.Count(string(resp.Body), "DTSTART"); n < 2 {
						t.Errorf("expanded recurrence: only %d DTSTART occurrences, want >= 2", n)
					}
					return nil
				},
			},
			{
				ID: "5.30a-filter-anyof-allof", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30a", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					for i, filter := range []string{
						// RFC 4791 has no anyof/allof "test" attribute (that is CardDAV only);
						// sibling prop-filters are implicitly ANDed.
						`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match>Valid</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`,
						`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match>Valid</C:text-match></C:prop-filter><C:prop-filter name="UID"><C:text-match>valid-event-1</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`,
					} {
						ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter))
						if err != nil {
							return err
						}
						if ms.FindHrefSuffix("/"+obj) == nil {
							t.Errorf("variant %d: event not matched", i)
						}
					}
					return nil
				},
			},
			{
				ID: "5.30b-nested-comp-filter-valarm", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30b", "VEVENT")
					obj := cal + "/alarm.ics"
					alarm := ical.Component("VALARM", []ical.Property{
						{Name: "ACTION", Value: "DISPLAY"},
						{Name: "TRIGGER", Params: "RELATED=START", Value: "-PT15M"},
						{Name: "DESCRIPTION", Value: "reminder"},
					})
					vevent := ical.Component("VEVENT", []ical.Property{
						{Name: "UID", Value: "alarm-1@caldavtest.local"},
						{Name: "DTSTAMP", Value: "20260101T000000Z"},
						{Name: "DTSTART", Value: "20260601T100000Z"},
						{Name: "DTEND", Value: "20260601T110000Z"},
					})
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, ical.SplitLines(string(ical.Nest(vevent, alarm)))...)
					lines = append(lines, "END:VCALENDAR")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", ical.Serialize(lines)); err != nil {
						return err
					}
					filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:comp-filter name="VALARM"/></C:comp-filter></C:comp-filter>`
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "5.30c-prop-filter-nested-time-range", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30c", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="DTSTART"><C:time-range start="20260601T000000Z" end="20260602T000000Z"/></C:prop-filter></C:comp-filter></C:comp-filter>`
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "5.30d-comp-and-prop-filter-same-level-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30d", "VEVENT")
					body := dav.CalendarQueryBody(`<C:comp-filter name="VCALENDAR"/><C:prop-filter name="SUMMARY"><C:text-match>x</C:text-match></C:prop-filter>`)
					resp, err := strictLegacyReport(ctx, t, "mixed comp-filter and prop-filter level", cal, body, nil)
					if err != nil {
						return err
					}
					strictLegacyExpectReportError(t, "mixed comp-filter and prop-filter level", resp, caldavNamespace, "valid-filter")
					return nil
				},
			},
			{
				ID: "5.30e-post-add-member", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30e", "VEVENT")
					opt, err := t.Fixtures.Options(ctx, cal)
					if err != nil {
						return err
					}
					if !strings.Contains(opt.Headers.Get("Accept-Post"), "text/calendar") {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", cal, testdata.MustGet("ical/valid/event.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					if resp.Status == 201 {
						t.ExpectHeaderPresent(resp.Headers, "Location")
						loc := resp.Headers.Get("Location")
						if loc != "" {
							path := strings.TrimPrefix(loc, t.Client.Base())
							t.Fixtures.Track(strings.TrimPrefix(path, "/"))
						}
					}
					return nil
				},
			},
			{
				ID: "5.30f-post-not-allowed-405", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30f", "VEVENT")
					opt, err := t.Fixtures.Options(ctx, cal)
					if err != nil {
						return err
					}
					if strings.Contains(opt.Headers.Get("Accept-Post"), "text/calendar") {
						return nil
					}
					payload := testdata.MustGet("ical/valid/event.ics")
					before, err := strictLegacyCaptureState(ctx, t, cal, "1")
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "POST", cal, payload, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					after, err := strictLegacyCaptureState(ctx, t, cal, "1")
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						location := resp.Headers.Get("Location")
						path, ok := strictLegacyLocationPath(t, cal, location)
						if !ok {
							return fmt.Errorf("POST acceptance returned no verifiable same-origin Location: %w", fixtures.ErrUnsupported)
						}
						if !strings.HasPrefix(path, strings.TrimSuffix(cal, "/")+"/") {
							t.Errorf("POST acceptance created a member outside the targeted calendar: %s", path)
							return nil
						}
						t.Fixtures.Track(path)
						stored, err := t.Fixtures.GET(ctx, path)
						if err != nil {
							return err
						}
						strictExpectStatus(t, "accepted POST member", stored, 200)
						if !ical.EqualUnordered(stored.Body, payload) {
							t.Errorf("accepted POST member did not preserve the submitted calendar object")
						}
						if len(after) != len(before)+1 {
							t.Errorf("accepted POST changed collection membership from %d to %d responses, want exactly one addition", len(before), len(after))
						}
						for href, value := range before {
							if after[href] != value {
								t.Errorf("accepted POST changed original collection member %s", href)
							}
						}
						return nil
					}
					strictLegacyCheckState(t, "rejected POST without Accept-Post advertisement", before, after)
					strictNoteStatus(t, "POST without Accept-Post advertisement", resp)
					if resp.Status < 400 || resp.Status >= 600 {
						t.Errorf("POST without Accept-Post advertisement returned HTTP %d, want a recorded 4xx/5xx or verified acceptance", resp.Status)
					}
					return nil
				},
			},
			{
				ID: "5.30g-free-busy-fbtype", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-30g", "VEVENT")
					obj := cal + "/transp.ics"
					evt := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "SUMMARY:Valid event", "SUMMARY:Transp\r\nTRANSP:TRANSPARENT")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(evt)); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					folded := normalizeWS(string(resp.Body))
					if hasFreeBusyProp(folded) {
						t.Errorf("transparent event reported as busy in free-busy")
					}
					return nil
				},
			},
			{
				ID: "5.31-put-get-conditional-put", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-31", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					etag := get.Headers.Get("ETag")
					if etag == "" {
						t.Errorf("GET missing ETag")
						return nil
					}
					evt2 := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "Valid event", "Updated event")
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, []byte(evt2), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"If-Match":     etag,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					return nil
				},
			},
			{
				ID: "5.32-delete-object-204", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-32", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "DELETE", obj, nil, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					return nil
				},
			},
			{
				ID: "5.33-delete-nonexistent-object-404", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-33", "VEVENT")
					path := cal + "/no-such.ics"
					resp, err := t.Fixtures.Request(ctx, "DELETE", path, nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "DELETE nonexistent calendar object", resp, 404)
					return strictLegacyAbsent(ctx, t, "DELETE nonexistent calendar object", path)
				},
			},
			{
				ID: "5.34-copy-move-between-calendars", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					src := mkCal(ctx, t, "cal-5-34-src", "VEVENT")
					dst := mkCal(ctx, t, "cal-5-34-dst", "VEVENT")
					obj := src + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					dstObj := dst + "/event.ics"
					resp, err := t.Fixtures.Request(ctx, "COPY", obj, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + dstObj,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					t.Fixtures.Track(dstObj)
					get, err := t.Fixtures.GET(ctx, dstObj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 200)
					t.ExpectBodyContainsFolded(get.Body, "UID:valid-event-1@caldavtest.local")
					return nil
				},
			},
			{
				ID: "5.35-move-event-to-addressbook", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access", "addressbook"},
				RequiresFunc: func(f *discovery.Features) bool {
					return calRequired(f) && f.AddressbookHome != ""
				},
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-35", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					ab := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.AddressbookHome, "ab-5-35"), "/")
					resp, err := t.Fixtures.Request(ctx, "MKCOL", ab, []byte(`<?xml version="1.0"?><mkcol xmlns="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav"><set><prop><resourcetype><collection/><C:addressbook/></resourcetype></prop></set></mkcol>`), nil)
					if err != nil {
						return err
					}
					if resp.Status != 201 {
						return fmt.Errorf("address book fixture MKCOL returned HTTP %d", resp.Status)
					}
					t.Fixtures.Track(ab)
					destination := ab + "/event.ics"
					t.Fixtures.Track(destination)
					before, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "MOVE source baseline", before, 200)
					beforeAB, err := strictLegacyCaptureState(ctx, t, ab, "1")
					if err != nil {
						return err
					}
					mv, err := t.Fixtures.Request(ctx, "MOVE", obj, nil, map[string]string{
						"Destination": t.Client.Root() + "/" + ab + "/event.ics",
					})
					if err != nil {
						return err
					}
					after, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					afterAB, err := strictLegacyCaptureState(ctx, t, ab, "1")
					if err != nil {
						return err
					}
					strictNoteStatus(t, "MOVE calendar object to address book", mv)
					if mv.Status < 400 || mv.Status >= 600 {
						t.Errorf("MOVE calendar object to address book returned HTTP %d, want a recorded 4xx/5xx", mv.Status)
					}
					strictLegacyCheckState(t, "MOVE calendar object to address book", beforeAB, afterAB)
					strictExpectStatus(t, "MOVE source after rejection", after, 200)
					if !ical.EqualUnordered(after.Body, before.Body) {
						t.Errorf("rejected MOVE changed the source calendar object")
					}
					return strictLegacyAbsent(ctx, t, "MOVE calendar object to address book", destination)
				},
			},
			{
				ID: "5.37-put-wrong-charset-415", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-37", "VEVENT")
					obj := cal + "/charset.ics"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, testdata.MustGet("ical/valid/event.ics"), map[string]string{"Content-Type": "text/calendar; charset=bogus-charset-xyz"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(obj)
						return nil
					}
					t.ExpectStatusIn(resp.Status, 415, 400, 403)
					return strictLegacyAbsent(ctx, t, "PUT calendar object with unknown charset", obj)
				},
			},
			{
				ID: "5.38-duplicate-uid", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-38", "VEVENT")
					original := testdata.MustGet("ical/valid/event.ics")
					if err := t.Fixtures.PUT(ctx, cal+"/a.ics", "text/calendar; charset=utf-8", original); err != nil {
						return err
					}
					t.Fixtures.Track(cal + "/b.ics")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/b.ics", original, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					strictExpectErrorIn(t, "duplicate calendar UID at another href", resp, caldavNamespace, "no-uid-conflict", 403, 409)
					strictNoteConflictHref(t, "no-uid-conflict", resp.Body, caldavNamespace, "no-uid-conflict")
					get, err := t.Fixtures.GET(ctx, cal+"/b.ics")
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					originalGet, err := t.Fixtures.GET(ctx, cal+"/a.ics")
					if err != nil {
						return err
					}
					strictExpectStatus(t, "original calendar object after UID conflict", originalGet, 200)
					if !ical.EqualUnordered(originalGet.Body, original) {
						t.Errorf("duplicate UID attempt changed the original calendar object")
					}
					return nil
				},
			},
			{
				ID: "5.39-calendar-query-on-plain-collection", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					plain := davGenericCol(t, "plain-5-39")
					if err := t.Fixtures.MKCOL(ctx, plain); err != nil {
						return err
					}
					resp, err := strictLegacyReport(ctx, t, "calendar-query on ordinary collection", plain, dav.CalendarQueryBody(
						`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter>`), nil)
					if err != nil {
						return err
					}
					return strictLegacyOrdinaryReport(ctx, t, plain, "calendar-query", resp)
				},
			},
			{
				ID: "5.40-free-busy-start-gt-end-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-40", "VEVENT")
					resp, err := strictLegacyReport(ctx, t, "free-busy-query with reversed time-range", cal, dav.FreeBusyQueryBody("20270101T000000Z", "20260101T000000Z"), nil)
					if err != nil {
						return err
					}
					strictLegacyExpectHTTPReportError(t, "free-busy-query with reversed time-range", resp, 400)
					return nil
				},
			},
			{
				ID: "5.41-calendar-data-limit-recurrence-set", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-41", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:limit-recurrence-set start="20260101T000000Z" end="20270101T000000Z"/></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					return nil
				},
			},
			{
				ID: "5.43-empty-filter-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-43", "VEVENT")
					resp, err := strictLegacyReport(ctx, t, "empty calendar-query filter", cal, dav.CalendarQueryBody(""), nil)
					if err != nil {
						return err
					}
					strictLegacyExpectReportError(t, "empty calendar-query filter", resp, caldavNamespace, "valid-filter")
					return nil
				},
			},
			{
				ID: "5.44-vtodo-due-time-range", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-44", "VEVENT", "VTODO")
					obj := cal + "/todo.ics"
					vtodo := ical.Component("VTODO", []ical.Property{
						{Name: "UID", Value: "todo-due-1@caldavtest.local"},
						{Name: "DTSTAMP", Value: "20260101T000000Z"},
						{Name: "DUE", Value: "20260605T100000Z"},
					})
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, ical.SplitLines(string(vtodo))...)
					lines = append(lines, "END:VCALENDAR")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", ical.Serialize(lines)); err != nil {
						return err
					}
					body := dav.CalendarQueryBody(`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VTODO"><C:time-range start="20260601T000000Z" end="20260610T000000Z"/></C:comp-filter></C:comp-filter>`)
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", body)
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "5.45-mkcalendar-no-calendar-resourcetype-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					home := strings.TrimPrefix(t.Feats.CalendarHome, "/")
					body := []byte(`<?xml version="1.0"?><C:mkcalendar xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop></D:set></C:mkcalendar>`)
					path := home + "/" + t.Fixtures.Path("nocaltype-5-45")
					t.Fixtures.Track(path)
					before, err := strictLegacyCaptureState(ctx, t, home, "1")
					if err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "MKCALENDAR", path, body, nil)
					if err != nil {
						return err
					}
					after, err := strictLegacyCaptureState(ctx, t, home, "1")
					if err != nil {
						return err
					}
					if resp.Status == 201 {
						ms, _, err := t.Fixtures.Propfind(ctx, path, "0", false, "<D:resourcetype/>")
						if err != nil {
							return err
						}
						t.ExpectResourcetype(ms, "/"+path, "collection")
						t.ExpectResourcetype(ms, "/"+path, "calendar")
						return nil
					}
					strictLegacyCheckState(t, "MKCALENDAR without calendar resourcetype", before, after)
					switch resp.Status {
					case 207:
						response := strictLegacyResponse(t, "MKCALENDAR without calendar resourcetype", path, resp)
						if response != nil {
							if strictPropstat(response, davNamespace, "resourcetype", 403, 409) == nil {
								t.Errorf("MKCALENDAR resourcetype refusal lacks a 403/409 resourcetype propstat")
							}
							strictExpectNo200Propstats(t, "MKCALENDAR without calendar resourcetype", response)
						}
					case 403, 409:
						strictExpectErrorIn(t, "MKCALENDAR without calendar resourcetype", resp, caldavNamespace, "initialize-calendar-collection", 403, 409)
					default:
						t.Errorf("MKCALENDAR without calendar resourcetype returned HTTP %d, want 201, 207, 403, or 409", resp.Status)
					}
					return strictLegacyAbsent(ctx, t, "MKCALENDAR without calendar resourcetype", path)
				},
			},
			{
				ID: "5.47-proppatch-protected-component-set", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-47", "VEVENT")
					property := `<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
					before, err := strictLegacyCaptureState(ctx, t, cal, "0", property)
					if err != nil {
						return err
					}
					body := dav.PropPatchSetBody(`<C:supported-calendar-component-set xmlns:C="urn:ietf:params:xml:ns:caldav"><C:comp name="VTODO"/></C:supported-calendar-component-set>`)
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", cal, body, nil)
					if err != nil {
						return err
					}
					after, err := strictLegacyCaptureState(ctx, t, cal, "0", property)
					if err != nil {
						return err
					}
					strictLegacyCheckState(t, "PROPPATCH protected component set", before, after)
					response := strictLegacyResponse(t, "PROPPATCH protected component set", cal, resp)
					if response != nil {
						if strictPropstat(response, caldavNamespace, "supported-calendar-component-set", 403) == nil {
							t.Errorf("PROPPATCH protected component set lacks a 403 supported-calendar-component-set propstat")
						}
						strictExpectNo200Propstats(t, "PROPPATCH protected component set", response)
					}
					found, err := strictHasXMLElement(resp.Body, davNamespace, "cannot-modify-protected-property")
					if err != nil {
						t.Errorf("PROPPATCH protected component set returned malformed XML: %v", err)
					} else if !found {
						t.Notef("SHOULD: protected component-set refusal omitted DAV:cannot-modify-protected-property")
					}
					return nil
				},
			},
			{
				ID: "5.48-supported-collation-set", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-48", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						`<C:supported-collation-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil {
						t.Errorf("no prop for /%s", cal)
						return nil
					}
					if !strings.Contains(r.Prop().InnerXML, "collation") {
						t.Errorf("supported-collation-set lists no collation: %.120s", r.Prop().InnerXML)
					}
					return nil
				},
			},
			{
				ID: "5.49-text-match-ascii-casemap", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-49", "VEVENT")
					obj := cal + "/event.ics"
					evt := icalEvent("tm-5-49@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "CaseTest Event")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", evt); err != nil {
						return err
					}
					filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match collation="i;ascii-casemap">casetest event</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "5.50-text-match-unicode-casemap", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-50", "VEVENT")
					ms0, _, err := t.Fixtures.Propfind(ctx, cal, "0", false,
						`<C:supported-collation-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r0 := ms0.FindHrefSuffix("/" + cal)
					if r0 == nil || r0.Prop() == nil || !strings.Contains(r0.Prop().InnerXML, "i;unicode-casemap") {
						// optional collation not advertised (RFC 4791 §7.5 only
						// requires i;ascii-casemap and i;octet)
						return nil
					}
					obj := cal + "/event.ics"
					evt := icalEvent("tm-5-50@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "Äpfel")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", evt); err != nil {
						return err
					}
					filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match collation="i;unicode-casemap">äPFEL</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "5.51-text-match-i-octet-byte-exact", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-51", "VEVENT")
					obj := cal + "/event.ics"
					evt := icalEvent("tm-5-51@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "CaseTest Event")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", evt); err != nil {
						return err
					}
					filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match collation="i;octet">casetest event</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter))
					if err != nil {
						return err
					}
					if ms.FindHrefSuffix("/"+obj) != nil {
						t.Errorf("i;octet text-match matched a case-differing SUMMARY; want byte-exact no-match")
					}
					// byte-exact match must still hit
					filter2 := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match collation="i;octet">CaseTest Event</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
					ms2, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter2))
					if err != nil {
						return err
					}
					t.ExpectHref(ms2, "/"+obj)
					return nil
				},
			},
			{
				ID: "5.52-text-match-default-collation", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-52", "VEVENT")
					obj := cal + "/event.ics"
					evt := icalEvent("tm-5-52@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "CaseTest Event")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", evt); err != nil {
						return err
					}
					// RFC 4791 §9.7.5: no collation attribute defaults to i;ascii-casemap
					filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match>Casetest event</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(filter))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					return nil
				},
			},
			{
				ID: "5.53-text-match-unsupported-collation", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-53", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", icalEvent("tm-5-53@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "x")); err != nil {
						return err
					}
					collation := "i;unadvertised-bogus"
					if !strictValidCollationIdentifier(collation) {
						t.Errorf("client fixture uses a wildcard collation identifier")
						return nil
					}
					filter := `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="SUMMARY"><C:text-match collation="` + collation + `">x</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter>`
					resp, err := strictLegacyReport(ctx, t, "calendar-query with unsupported collation", cal, dav.CalendarQueryBody(filter), nil)
					if err != nil {
						return err
					}
					strictLegacyExpectReportError(t, "calendar-query with unsupported collation", resp, caldavNamespace, "supported-collation")
					return nil
				},
			},
			{
				ID: "5.54-calendar-data-allprop", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-54", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:comp name="VCALENDAR"><C:allprop/><C:allcomp/></C:comp></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					folded := normalizeWS(string(resp.Body))
					for _, p := range []string{"UID:valid-event-1", "DTSTART:20260601T100000Z", "DTEND:20260601T110000Z", "SUMMARY:Valid event", "DTSTAMP:20260101T000000Z"} {
						if !strings.Contains(folded, normalizeWS(p)) {
							t.Errorf("allprop calendar-data missing %q", p)
						}
					}
					return nil
				},
			},
			{
				ID: "5.55-calendar-data-partial-comp-prop", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-55", "VEVENT")
					obj := cal + "/event.ics"
					evt := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "SUMMARY:Valid event", "SUMMARY:Partial event\r\nDESCRIPTION:must-not-appear")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(evt)); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:comp name="VCALENDAR"><C:comp name="VEVENT"><C:prop name="SUMMARY"/><C:prop name="DTSTART"/></C:comp></C:comp></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					folded := normalizeWS(string(resp.Body))
					if !strings.Contains(folded, "SUMMARY:Partial event") || !strings.Contains(folded, "DTSTART:20260601T100000Z") {
						t.Errorf("partial calendar-data missing SUMMARY/DTSTART")
					}
					if strings.Contains(folded, "must-not-appear") || strings.Contains(folded, "DESCRIPTION") {
						t.Errorf("partial calendar-data leaked DESCRIPTION")
					}
					return nil
				},
			},
			{
				ID: "5.56-calendar-data-allcomp-valarm", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-56", "VEVENT")
					obj := cal + "/alarm.ics"
					alarm := ical.Component("VALARM", []ical.Property{
						{Name: "ACTION", Value: "DISPLAY"},
						{Name: "TRIGGER", Params: "RELATED=START", Value: "-PT15M"},
						{Name: "DESCRIPTION", Value: "reminder"},
					})
					vevent := ical.Component("VEVENT", []ical.Property{
						{Name: "UID", Value: "alarm-5-56@caldavtest.local"},
						{Name: "DTSTAMP", Value: "20260101T000000Z"},
						{Name: "DTSTART", Value: "20260601T100000Z"},
						{Name: "DTEND", Value: "20260601T110000Z"},
					})
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, ical.SplitLines(string(ical.Nest(vevent, alarm)))...)
					lines = append(lines, "END:VCALENDAR")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", ical.Serialize(lines)); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:comp name="VCALENDAR"><C:allcomp/></C:comp></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					if !strings.Contains(normalizeWS(string(resp.Body)), "BEGIN:VALARM") {
						t.Errorf("allcomp calendar-data missing nested VALARM")
					}
					return nil
				},
			},
			{
				ID: "5.57-multiget-partial-calendar-data", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-57", "VEVENT")
					obj := cal + "/event.ics"
					evt := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "SUMMARY:Valid event", "SUMMARY:Multiget event\r\nDESCRIPTION:must-not-appear")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(evt)); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:comp name="VCALENDAR"><C:comp name="VEVENT"><C:prop name="SUMMARY"/></C:comp></C:comp></C:calendar-data></D:prop><D:href>/` + obj + `</D:href></C:calendar-multiget>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					folded := normalizeWS(string(resp.Body))
					if !strings.Contains(folded, "SUMMARY:Multiget event") {
						t.Errorf("multiget partial calendar-data missing SUMMARY")
					}
					if strings.Contains(folded, "must-not-appear") || strings.Contains(folded, "DESCRIPTION") {
						t.Errorf("multiget partial calendar-data leaked DESCRIPTION")
					}
					return nil
				},
			},
			{
				ID: "5.58-prop-directly-under-calendar-data-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-58", "VEVENT")
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:prop name="SUMMARY"/></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := strictLegacyReport(ctx, t, "property directly under calendar-data", cal, body, nil)
					if err != nil {
						return err
					}
					strictLegacyExpectHTTPReportError(t, "property directly under calendar-data", resp, 400)
					return nil
				},
			},
			{
				ID: "5.59-expand-with-comp-prop-selection", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-59", "VEVENT")
					obj := cal + "/rec.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/recurring.ics")); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:comp name="VCALENDAR"><C:comp name="VEVENT"><C:prop name="SUMMARY"/><C:prop name="DTSTART"/></C:comp></C:comp><C:expand start="20260601T000000Z" end="20260610T000000Z"/></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:time-range start="20260601T000000Z" end="20260610T000000Z"/></C:comp-filter></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					folded := normalizeWS(string(resp.Body))
					if n := strings.Count(folded, "DTSTART"); n < 2 {
						t.Errorf("expand+partial: only %d DTSTART occurrences, want >= 2", n)
					}
					if !strings.Contains(folded, "SUMMARY:Recurring event") {
						t.Errorf("expand+partial: SUMMARY missing")
					}
					if strings.Contains(folded, "UID:recurring-1") {
						t.Errorf("expand+partial: UID leaked despite prop selection of SUMMARY/DTSTART only")
					}
					return nil
				},
			},
			{
				ID: "5.62-free-busy-transparent-no-busy", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-62", "VEVENT")
					obj := cal + "/transp.ics"
					evt := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "SUMMARY:Valid event", "SUMMARY:Transp\r\nTRANSP:TRANSPARENT")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(evt)); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					if hasFreeBusyProp(normalizeWS(string(resp.Body))) {
						t.Notef("SHOULD: TRANSP:TRANSPARENT event produced a BUSY period instead of being excluded from free-busy-query")
					}
					return nil
				},
			},
			{
				ID: "5.63-free-busy-tentative-busy-tentative", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-63", "VEVENT")
					obj := cal + "/tent.ics"
					evt := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "SUMMARY:Valid event", "SUMMARY:Tentative\r\nSTATUS:TENTATIVE")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(evt)); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					if !strings.Contains(normalizeWS(string(resp.Body)), "BUSY-TENTATIVE") {
						t.Notef("SHOULD: STATUS:TENTATIVE event was not reported as FBTYPE:BUSY-TENTATIVE using the RFC 4791 §7.10 mapping")
					}
					return nil
				},
			},
			{
				ID: "5.64-free-busy-cancelled-no-busy", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-64", "VEVENT")
					obj := cal + "/canc.ics"
					evt := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "SUMMARY:Valid event", "SUMMARY:Cancelled\r\nSTATUS:CANCELLED")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(evt)); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					if hasFreeBusyProp(normalizeWS(string(resp.Body))) {
						t.Notef("SHOULD: STATUS:CANCELLED event produced a busy period instead of using the RFC 4791 §7.10 FREE mapping")
					}
					return nil
				},
			},
			{
				ID: "5.65-free-busy-period-matches-window", Group: "caldav-core", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-65", "VEVENT")
					obj := cal + "/event.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260601T000000Z", "20260602T000000Z"), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					folded := normalizeWS(string(resp.Body))
					if !hasFreeBusyProp(folded) {
						t.Errorf("free-busy-query response missing FREEBUSY period")
					}
					if !strings.Contains(folded, "20260601T100000Z/20260601T110000Z") {
						t.Errorf("FREEBUSY period does not match event window 20260601T100000Z/20260601T110000Z: %.200s", folded)
					}
					return nil
				},
			},
			{
				ID: "5.66-free-busy-query-no-time-range-400", Group: "caldav-core", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-5-66", "VEVENT")
					body := []byte(`<?xml version="1.0"?><C:free-busy-query xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					resp, err := strictLegacyReport(ctx, t, "free-busy-query without time-range", cal, body, nil)
					if err != nil {
						return err
					}
					strictLegacyExpectHTTPReportError(t, "free-busy-query without time-range", resp, 400)
					return nil
				},
			},
		},
	})
}

var freeBusyPropRe = regexp.MustCompile(`FREEBUSY[;:]`)

// hasFreeBusyProp reports whether s contains a FREEBUSY property line, with or
// without parameters (e.g. "FREEBUSY;FBTYPE=BUSY:..."); VFREEBUSY does not match.
func hasFreeBusyProp(s string) bool { return freeBusyPropRe.MatchString(s) }
