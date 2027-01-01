package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
	"caldavtest/internal/testdata"
)

// registerPayload wires roadmap section 10 (iCalendar/vCard payload
// validation, RFC 5545 / 6350 / 6764). Cases are added one roadmap test at
// a time.
func registerPayload(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "payload",
		Cases: []harness.Case{
			{
				ID: "10.1-vevent-vtodo-vjournal-roundtrip", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-1", "VEVENT", "VTODO", "VJOURNAL")
					for i, f := range []string{"ical/valid/event.ics", "ical/valid/todo.ics"} {
						obj := cal + "/" + strconv.Itoa(i) + ".ics"
						payload := testdata.MustGet(f)
						if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", payload); err != nil {
							return err
						}
						data, err := reportData(ctx, t, cal, obj, false)
						if err != nil {
							return err
						}
						if !ical.EqualUnordered([]byte(data), payload) {
							t.Errorf("fixture %s did not round-trip via calendar-data", f)
						}
					}
					return nil
				},
			},
			{
				ID: "10.3-invalid-datetime", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-3", "VEVENT")
					probe := strictNewCalendarDataProbe("legacy-invalid-datetime", "valid-calendar-data", "text/calendar; charset=utf-8", "bad-dtstart@caldavtest.local", testdata.MustGet("ical/invalid/bad-dtstart.ics"))
					return strictRunCalendarDataProbe(ctx, t, cal, probe)
				},
			},
			{
				ID: "10.5-orphan-recurrence-id-accepted", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-5", "VEVENT")
					obj := cal + "/orphan.ics"
					original := testdata.MustGet("ical/valid/recurrence-override-only.ics")
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, original, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					strictNoteStatus(t, "PUT recurrence override without master", resp)
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("recurrence override without master was rejected with HTTP %d", resp.Status)
						return nil
					}
					t.Fixtures.Track(obj)
					for _, query := range []struct {
						name   string
						data   string
						filter string
					}{
						{name: "calendar-query", data: "<C:calendar-data/>", filter: `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter>`},
						{name: "recurrence expansion", data: `<C:calendar-data><C:expand start="20260605T000000Z" end="20260606T000000Z"/></C:calendar-data>`, filter: `<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:time-range start="20260605T000000Z" end="20260606T000000Z"/></C:comp-filter></C:comp-filter>`},
					} {
						body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop>` + query.data + `</D:prop><C:filter>` + query.filter + `</C:filter></C:calendar-query>`)
						report, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "1"})
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, query.name+" for override without master", report, 207) {
							continue
						}
						ms := t.ExpectMultistatus(report)
						if ms == nil {
							continue
						}
						if len(ms.Responses) != 1 {
							t.Errorf("%s returned %d responses, want exactly the one override", query.name, len(ms.Responses))
							continue
						}
						root, xmlErr := strictParseXML(report.Body)
						if xmlErr != nil {
							t.Errorf("%s returned malformed XML: %v", query.name, xmlErr)
							continue
						}
						response := strictXMLResponse(root, obj)
						if response == nil {
							t.Errorf("%s omitted the override href %s", query.name, obj)
							continue
						}
						data := strictXMLProperty(response, caldavNamespace, "calendar-data", 200)
						if data == nil || !ical.EqualUnordered([]byte(strictXMLText(data)), []byte(strings.TrimSpace(string(original)))) {
							t.Errorf("%s did not return exactly the represented override instance", query.name)
						}
					}
					return nil
				},
			},
			{
				ID: "10.6-recurring-expand", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-6", "VEVENT")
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
					if n := strings.Count(string(resp.Body), "DTSTART"); n < 5 {
						t.Errorf("expand: %d DTSTART, want >= 5 (COUNT=5 recurrence)", n)
					}
					return nil
				},
			},
			{
				ID: "10.7-vcard-30-40-roundtrip", Group: "payload", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-10-7")
					for i, f := range []string{"vcard/valid/vcard30.vcf", "vcard/valid/vcard40.vcf"} {
						obj := ab + "/" + strconv.Itoa(i) + ".vcf"
						payload := testdata.MustGet(f)
						version := "4.0"
						if strings.Contains(string(payload), "VERSION:3.0") {
							version = "3.0"
						}
						if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8; version="+version, payload); err != nil {
							return err
						}
						data, err := reportData(ctx, t, ab, obj, true, version)
						if err != nil {
							return err
						}
						strictBoundaryCompareXML(t, "fixture "+f+" address-data round-trip", payload, []byte(data), version)
					}
					return nil
				},
			},
			{
				ID: "10.9-vcard-invalid-email", Group: "payload", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-10-9")
					uid := "urn:uuid:6ba7b810-9dad-11d1-80b4-00c04fd430c8"
					payload := []byte(strings.Replace(string(testdata.MustGet("vcard/invalid/bad-email.vcf")), "UID:bademail@caldavtest.local", "UID:"+uid, 1))
					baseline := []byte(strings.Replace(string(testdata.MustGet("vcard/valid/vcard40.vcf")), "UID;VALUE=text:card-1@caldavtest.local", "UID:"+uid, 1))
					return strictLegacyCardProbe(ctx, t, ab, "invalid-email", "4.0", payload, baseline)
				},
			},
			{
				ID: "10.12-long-line-unfolded", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-12", "VEVENT")
					path := cal + "/long.ics"
					payload := testdata.MustGet("ical/invalid/long-line.ics")
					t.Fixtures.Track(path)
					resp, err := t.Fixtures.Request(ctx, "PUT", path, payload, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						strictExpectStatus(t, "PUT accepted long-line calendar object", resp, 200, 201, 204)
						get, err := t.Fixtures.GET(ctx, path)
						if err != nil {
							return err
						}
						strictExpectStatus(t, "GET accepted long-line calendar object", get, 200)
						if !ical.EqualUnordered(get.Body, payload) {
							t.Errorf("accepted long-line calendar object changed semantically")
						}
						for _, line := range strings.Split(string(get.Body), "\r\n") {
							if len(line) > 75 {
								t.Notef("SHOULD: server returned an unfolded %d-octet content line", len(line))
								break
							}
						}
						return nil
					}
					strictNoteStatus(t, "PUT rejected long-line calendar object", resp)
					if resp.Status < 400 || resp.Status >= 600 {
						t.Errorf("PUT long-line calendar object returned HTTP %d, want verified acceptance or a recorded 4xx/5xx", resp.Status)
					}
					return strictLegacyAbsent(ctx, t, "PUT rejected long-line calendar object", path)
				},
			},
			{
				ID: "10.13-valarm-nested-roundtrip", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-13", "VEVENT")
					obj := cal + "/alarm.ics"
					alarm := ical.Component("VALARM", []ical.Property{
						{Name: "ACTION", Value: "DISPLAY"},
						{Name: "TRIGGER", Params: "RELATED=START", Value: "-PT15M"},
						{Name: "DESCRIPTION", Value: "reminder"},
					})
					vevent := ical.Component("VEVENT", []ical.Property{
						{Name: "UID", Value: "alarm-nested@caldavtest.local"},
						{Name: "DTSTAMP", Value: "20260101T000000Z"},
						{Name: "DTSTART", Value: "20260601T100000Z"},
						{Name: "DTEND", Value: "20260601T110000Z"},
					})
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, ical.SplitLines(string(ical.Nest(vevent, alarm)))...)
					lines = append(lines, "END:VCALENDAR")
					payload := ical.Serialize(lines)
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, payload, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					t.Fixtures.Track(obj)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectBodyContainsFolded(get.Body, "BEGIN:VALARM")
					return nil
				},
			},
			{
				ID: "10.14-duplicate-uid-in-resource", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-14", "VEVENT")
					component := func(uid, dtstart, dtend string) []byte {
						return ical.Component("VEVENT", []ical.Property{
							{Name: "UID", Value: uid},
							{Name: "DTSTAMP", Value: "20260101T000000Z"},
							{Name: "DTSTART", Value: dtstart},
							{Name: "DTEND", Value: dtend},
						})
					}
					wrap := func(components ...[]byte) []byte {
						lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
						for _, comp := range components {
							lines = append(lines, ical.SplitLines(string(comp))...)
						}
						lines = append(lines, "END:VCALENDAR")
						return ical.Serialize(lines)
					}
					for i, payload := range [][]byte{
						wrap(component("dup-in-resource-a@caldavtest.local", "20260601T100000Z", "20260601T110000Z"), component("dup-in-resource-b@caldavtest.local", "20260602T100000Z", "20260602T110000Z")),
						wrap(component("dup-in-resource@caldavtest.local", "20260601T100000Z", "20260601T110000Z"), component("dup-in-resource@caldavtest.local", "20260602T100000Z", "20260602T110000Z")),
					} {
						obj := cal + "/dup-" + strconv.Itoa(i) + ".ics"
						t.Fixtures.Track(obj)
						resp, err := t.Fixtures.Request(ctx, "PUT", obj, payload, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
						if err != nil {
							return err
						}
						if i == 1 && resp.Status >= 200 && resp.Status < 300 {
							continue
						}
						strictExpectErrorIn(t, "invalid same-type components in calendar object", resp, caldavNamespace, "valid-calendar-object-resource", 403, 409)
						get, err := t.Fixtures.GET(ctx, obj)
						if err != nil {
							return err
						}
						t.ExpectStatus(get.Status, 404)
					}
					obj := cal + "/overwrite.ics"
					original := wrap(component("original-uid@caldavtest.local", "20260601T100000Z", "20260601T110000Z"))
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", original); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, wrap(component("changed-uid@caldavtest.local", "20260601T100000Z", "20260601T110000Z")), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					strictExpectErrorIn(t, "overwrite changing calendar UID", resp, caldavNamespace, "no-uid-conflict", 403, 409)
					strictNoteConflictHref(t, "no-uid-conflict on UID-changing overwrite", resp.Body, caldavNamespace, "no-uid-conflict")
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "original object after UID-changing overwrite", get, 200)
					if !ical.EqualUnordered(get.Body, original) {
						t.Errorf("UID-changing overwrite replaced the original calendar object")
					}
					return nil
				},
			},
			{
				ID: "10.15-vtimezone-tzoid-roundtrip", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-15", "VEVENT")
					obj := cal + "/tz.ics"
					vtz := ical.Component("VTIMEZONE", []ical.Property{
						{Name: "TZID", Value: "TestZone"},
					})
					std := ical.Component("STANDARD", []ical.Property{
						{Name: "DTSTART", Value: "19701101T020000"},
						{Name: "TZOFFSETFROM", Value: "+0000"},
						{Name: "TZOFFSETTO", Value: "+0000"},
					})
					vtzLines := ical.SplitLines(string(ical.Nest(vtz, std)))
					vevent := ical.Component("VEVENT", []ical.Property{
						{Name: "UID", Value: "tzoid@caldavtest.local"},
						{Name: "DTSTAMP", Value: "20260101T000000Z"},
						{Name: "DTSTART", Params: "TZID=TestZone", Value: "20260601T100000"},
						{Name: "DTEND", Params: "TZID=TestZone", Value: "20260601T110000"},
					})
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, vtzLines...)
					lines = append(lines, ical.SplitLines(string(vevent))...)
					lines = append(lines, "END:VCALENDAR")
					payload := ical.Serialize(lines)
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", payload); err != nil {
						return err
					}
					data, err := reportData(ctx, t, cal, obj, false)
					if err != nil {
						return err
					}
					if !strings.Contains(normalizeWS(data), "VTIMEZONE") ||
						!strings.Contains(normalizeWS(data), "TZID=TestZone") {
						t.Errorf("VTIMEZONE/TZOID did not round-trip")
					}
					return nil
				},
			},
			{
				ID: "10.16-all-day-event", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-16", "VEVENT")
					obj := cal + "/allday.ics"
					vevent := ical.Component("VEVENT", []ical.Property{
						{Name: "UID", Value: "allday@caldavtest.local"},
						{Name: "DTSTAMP", Value: "20260101T000000Z"},
						{Name: "DTSTART", Params: "VALUE=DATE", Value: "20260601"},
					})
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, ical.SplitLines(string(vevent))...)
					lines = append(lines, "END:VCALENDAR")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", ical.Serialize(lines)); err != nil {
						return err
					}
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryTimeRangeBody("20260601T000000Z", "20260602T000000Z"))
					if err != nil {
						return err
					}
					t.ExpectHref(ms, "/"+obj)
					ms2, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryTimeRangeBody("20260603T000000Z", "20260604T000000Z"))
					if err != nil {
						return err
					}
					if ms2.FindHrefSuffix("/"+obj) != nil {
						t.Errorf("all-day event matched outside its day")
					}
					return nil
				},
			},
			{
				ID: "10.17-rrule-rdate-exdate-expand", Group: "payload", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-17", "VEVENT")
					obj := cal + "/rrule.ics"
					vevent := ical.Component("VEVENT", []ical.Property{
						{Name: "UID", Value: "rrule@caldavtest.local"},
						{Name: "DTSTAMP", Value: "20260101T000000Z"},
						{Name: "DTSTART", Value: "20260601T100000Z"},
						{Name: "DTEND", Value: "20260601T110000Z"},
						{Name: "RRULE", Value: "FREQ=DAILY;COUNT=5"},
						{Name: "RDATE", Value: "20260610T100000Z"},
						{Name: "EXDATE", Value: "20260603T100000Z"},
					})
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, ical.SplitLines(string(vevent))...)
					lines = append(lines, "END:VCALENDAR")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", ical.Serialize(lines)); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data><C:expand start="20260601T000000Z" end="20260615T000000Z"/></C:calendar-data></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:time-range start="20260601T000000Z" end="20260615T000000Z"/></C:comp-filter></C:comp-filter></C:filter></C:calendar-query>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					if n := strings.Count(string(resp.Body), "DTSTART"); n != 5 {
						t.Errorf("expand: %d DTSTART, want exactly 5 (5 RRULE - 1 EXDATE + 1 RDATE)", n)
					}
					return nil
				},
			},
			{
				ID: "10.19-invalid-prop-name", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-19", "VEVENT")
					probe := strictNewCalendarDataProbe("legacy-invalid-property-name", "valid-calendar-data", "text/calendar; charset=utf-8", "bad-prop@caldavtest.local", testdata.MustGet("ical/invalid/bad-prop-name.ics"))
					return strictRunCalendarDataProbe(ctx, t, cal, probe)
				},
			},
		},
	})
}

// reportData reads an object's calendar-data/address-data back through a
// multiget REPORT (those properties are REPORT-only; RFC 4791 §9.6, RFC 6352 §10.4).
func getVCard(ctx context.Context, t *harness.T, obj, version string) (*client.Response, error) {
	resp, err := t.Fixtures.Request(ctx, "GET", obj, nil, map[string]string{"Accept": "text/vcard; version=" + version})
	if err != nil {
		return nil, err
	}
	if resp.Status == 406 {
		return t.Fixtures.GET(ctx, obj)
	}
	return resp, nil
}

func reportData(ctx context.Context, t *harness.T, collection, obj string, addr bool, vcardVersion ...string) (string, error) {
	prop := "calendar-data"
	if addr {
		prop = "address-data"
	}
	ver := ""
	if len(vcardVersion) > 0 {
		ver = vcardVersion[0]
	}
	ms, _, err := t.Fixtures.REPORT(ctx, collection, "1", dav.MultigetBodyVersion(prop, []string{"/" + obj}, ver))
	if err != nil {
		return "", err
	}
	r := ms.FindHrefSuffix("/" + obj)
	if r == nil || r.Prop() == nil {
		return "", fmt.Errorf("multiget returned no data for %s", obj)
	}
	if addr {
		return r.Prop().AddressData, nil
	}
	return r.Prop().CalendarData, nil
}
