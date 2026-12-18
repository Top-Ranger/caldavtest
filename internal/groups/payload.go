package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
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
				ID: "10.2-missing-required-props", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-2", "VEVENT")
					noDtstamp := strings.ReplaceAll(string(testdata.MustGet("ical/valid/event.ics")), "DTSTAMP:20260101T000000Z\r\n", "")
					for i, payload := range [][]byte{
						testdata.MustGet("ical/invalid/missing-uid.ics"),
						[]byte(noDtstamp),
					} {
						resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/"+strconv.Itoa(i)+".ics", payload, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
						if err != nil {
							return err
						}
						if resp.Status >= 200 && resp.Status < 300 {
							t.Fixtures.Track(cal + "/" + strconv.Itoa(i) + ".ics")
							continue
						}
						if resp.Status != 400 && resp.Status != 403 && resp.Status != 415 {
							t.Errorf("variant %d: status %d, want 400/403/415", i, resp.Status)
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
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/bad.ics", testdata.MustGet("ical/invalid/bad-dtstart.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/bad.ics")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 415)
					return nil
				},
			},
			{
				ID: "10.4-valarm-top-level", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-4", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/alarm.ics", testdata.MustGet("ical/invalid/valarm-top-level.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/alarm.ics")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 415)
					return nil
				},
			},
			{
				ID: "10.5-orphan-recurrence-id", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-5", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/orphan.ics", testdata.MustGet("ical/valid/recurrence-override-only.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/orphan.ics")
					}
					ms, _, err := t.Fixtures.REPORT(ctx, cal, "1", dav.CalendarQueryBody(
						`<C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter>`))
					if err != nil {
						t.Errorf("calendar-query after orphan RECURRENCE-ID failed: %v", err)
						return nil
					}
					_ = ms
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
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, nil)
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
						if !ical.EqualUnordered([]byte(data), payload) {
							t.Errorf("fixture %s did not round-trip via address-data", f)
						}
					}
					return nil
				},
			},
			{
				ID: "10.8-vcard-missing-version-fn", Group: "payload", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-10-8")
					for i, f := range []string{"vcard/invalid/missing-fn.vcf", "vcard/invalid/missing-version.vcf"} {
						resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/"+strconv.Itoa(i)+".vcf", testdata.MustGet(f), map[string]string{"Content-Type": "text/vcard; charset=utf-8"})
						if err != nil {
							return err
						}
						if resp.Status >= 200 && resp.Status < 300 {
							t.Fixtures.Track(ab + "/" + strconv.Itoa(i) + ".vcf")
							continue
						}
						if resp.Status != 400 && resp.Status != 403 && resp.Status != 415 {
							t.Errorf("fixture %s: status %d, want 400/403/415", f, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "10.9-vcard-invalid-email", Group: "payload", Kind: harness.Negative,
				Requires: []string{"addressbook"}, RequiresFunc: abRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-10-9")
					resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/bad.vcf", testdata.MustGet("vcard/invalid/bad-email.vcf"), map[string]string{"Content-Type": "text/vcard; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(ab + "/bad.vcf")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 415)
					return nil
				},
			},
			{
				ID: "10.10-oversized-resource", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-10", "VEVENT")
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false, "<D:max-resource-size/>")
					if err != nil {
						return err
					}
					size := int64(8 << 20)
					if r := ms.FindHrefSuffix("/" + cal); r != nil && r.Prop() != nil && r.Prop().MaxResourceSize > 0 && r.Prop().MaxResourceSize < size {
						size = r.Prop().MaxResourceSize + 1
					}
					body := make([]byte, size)
					prefix := "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:big@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nDTEND:20260601T110000Z\r\nDESCRIPTION:"
					suffix := "\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
					copy(body, []byte(prefix))
					for i := len(prefix); i < int(size)-len(suffix); i++ {
						body[i] = 'x'
					}
					copy(body[int(size)-len(suffix):], []byte(suffix))
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/big.ics", body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/big.ics")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 413, 403, 507)
					return nil
				},
			},
			{
				ID: "10.11-bare-lf-rejected", Group: "payload", Kind: harness.Negative,
				RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) || abRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					if calRequired(t.Feats) {
						cal := mkCal(ctx, t, "cal-10-11", "VEVENT")
						resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/barelf.ics", testdata.MustGet("ical/invalid/bare-lf.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
						if err != nil {
							return err
						}
						if resp.Status >= 200 && resp.Status < 300 {
							t.Fixtures.Track(cal + "/barelf.ics")
						} else if resp.Status != 400 && resp.Status != 403 && resp.Status != 415 {
							t.Errorf("ical bare LF: status %d, want 400/403/415", resp.Status)
						}
					}
					if abRequired(t.Feats) {
						ab := mkAB(ctx, t, "ab-10-11")
						resp, err := t.Fixtures.Request(ctx, "PUT", ab+"/barelf.vcf", testdata.MustGet("vcard/invalid/bare-lf.vcf"), map[string]string{"Content-Type": "text/vcard; charset=utf-8"})
						if err != nil {
							return err
						}
						if resp.Status >= 200 && resp.Status < 300 {
							t.Fixtures.Track(ab + "/barelf.vcf")
						} else if resp.Status != 400 && resp.Status != 403 && resp.Status != 415 {
							t.Errorf("vcard bare LF: status %d, want 400/403/415", resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "10.12-long-line-unfolded", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-12", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/long.ics", testdata.MustGet("ical/invalid/long-line.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/long.ics")
						get, err := t.Fixtures.GET(ctx, cal+"/long.ics")
						if err != nil {
							return err
						}
						for _, line := range strings.Split(string(get.Body), "\r\n") {
							if len(line) > 75 {
								t.Errorf("server stored unfolded %d-octet line (must fold on ingest or reject)", len(line))
								break
							}
						}
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 415)
					return nil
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
					mk := func(dtstart string) []byte {
						return ical.Component("VEVENT", []ical.Property{
							{Name: "UID", Value: "dup-in-resource@caldavtest.local"},
							{Name: "DTSTAMP", Value: "20260101T000000Z"},
							{Name: "DTSTART", Value: dtstart},
							{Name: "DTEND", Value: "20260601T110000Z"},
						})
					}
					lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//caldavtest//EN"}
					lines = append(lines, ical.SplitLines(string(mk("20260601T100000Z")))...)
					lines = append(lines, ical.SplitLines(string(mk("20260602T100000Z")))...)
					lines = append(lines, "END:VCALENDAR")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/dup.ics", ical.Serialize(lines), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/dup.ics")
					} else if resp.Status != 400 && resp.Status != 403 && resp.Status != 415 {
						t.Errorf("duplicate UID in one resource: status %d, want 400/403/415 or 2xx (documented)", resp.Status)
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
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, nil)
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
				ID: "10.18-malformed-duration", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-18", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/dur.ics", testdata.MustGet("ical/invalid/bad-duration.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/dur.ics")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 415)
					return nil
				},
			},
			{
				ID: "10.19-invalid-prop-name", Group: "payload", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-10-19", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/prop.ics", testdata.MustGet("ical/invalid/bad-prop-name.ics"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/prop.ics")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 415)
					return nil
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
