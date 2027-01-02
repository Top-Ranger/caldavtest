package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictVTimezoneProbe struct {
	name string
	body []byte
}

func strictVTimezoneEvent(uid, tzid, dtstart, dtend string) []byte {
	event := ical.Component("VEVENT", []ical.Property{
		{Name: "UID", Value: uid},
		{Name: "DTSTAMP", Value: "20260101T000000Z"},
		{Name: "DTSTART", Params: "TZID=" + tzid, Value: dtstart},
		{Name: "DTEND", Params: "TZID=" + tzid, Value: dtend},
		{Name: "SUMMARY", Value: "VTIMEZONE test " + uid},
	})
	return event
}

func strictVTimezoneCalendar(tz ical.Timezone, events ...[]byte) []byte {
	return ical.CalendarWithTimezone(tz, events...)
}

func strictVTimezonePutObject(ctx context.Context, t *harness.T, calendar, name string, body []byte) (string, error) {
	path := calendar + "/" + name + ".ics"
	if err := t.Fixtures.PUT(ctx, path, "text/calendar; charset=utf-8", body); err != nil {
		return "", err
	}
	return path, nil
}

func strictVTimezoneExpectInvalidObject(t *harness.T, label string, respStatus int, respBody []byte) {
	if respStatus >= 200 && respStatus < 300 {
		t.Errorf("%s: status %d, want 403/409 rejection for invalid VTIMEZONE", label, respStatus)
		return
	}
	if respStatus != http.StatusForbidden && respStatus != http.StatusConflict {
		t.Errorf("%s: status %d, want 403 or 409", label, respStatus)
		return
	}
	strictExpectXMLElement(t, label, respBody, caldavNamespace, "valid-calendar-data")
}

func strictRunVTimezoneStructureRoundtrip(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-structure"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-structure", "VEVENT"); err != nil {
		return err
	}

	probes := []struct {
		name string
		tz   ical.Timezone
	}{
		{
			name: "fixed-offset",
			tz:   ical.FixedOffsetTimezone("Test/FixedPlus0530", "+0530"),
		},
		{
			name: "fixed-offset-negative",
			tz:   ical.FixedOffsetTimezone("Test/FixedMinus0330", "-0330"),
		},
		{
			name: "fixed-offset-seconds",
			tz:   ical.FixedOffsetTimezone("Test/FixedSeconds", "+052730"),
		},
		{
			name: "simple-dst",
			tz:   ical.SimpleDSTTimezone("Test/SimpleDST", "+0100", "+0200"),
		},
		{
			name: "with-optional-props",
			tz: ical.Timezone{
				TZID:    "Test/Optional",
				LastMod: "20260101T000000Z",
				TZURL:   "https://example.test/tz/optional.ics",
				Extra:   []ical.Property{{Name: "X-CUSTOM-TZ", Value: "custom"}},
				Observances: []ical.Observance{
					ical.StandardObservance("19701101T020000", "+0000", "+0000",
						ical.Property{Name: "TZNAME", Value: "Test & Zone"},
						ical.Property{Name: "COMMENT", Value: "Standard time"},
					),
				},
			},
		},
		{
			name: "multiple-observances",
			tz: ical.Timezone{
				TZID: "Test/Historical",
				Observances: []ical.Observance{
					ical.StandardObservance("19000101T000000", "-0500", "-0500",
						ical.Property{Name: "TZNAME", Value: "LMT"},
					),
					ical.StandardObservance("19180101T000000", "-0500", "-0500",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU;UNTIL=20061105T060000Z"},
						ical.Property{Name: "TZNAME", Value: "EST"},
					),
					ical.DaylightObservance("19180101T000000", "-0500", "-0400",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU;UNTIL=20061105T060000Z"},
						ical.Property{Name: "TZNAME", Value: "EDT"},
					),
					ical.StandardObservance("20071104T020000", "-0400", "-0500",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"},
						ical.Property{Name: "TZNAME", Value: "EST"},
					),
					ical.DaylightObservance("20070311T020000", "-0500", "-0400",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU"},
						ical.Property{Name: "TZNAME", Value: "EDT"},
					),
				},
			},
		},
		{
			name: "rdate-observance",
			tz: ical.Timezone{
				TZID: "Test/RDate",
				Observances: []ical.Observance{
					ical.StandardObservance("19701101T020000", "+0200", "+0100",
						ical.Property{Name: "RDATE", Value: "20261025T030000"},
						ical.Property{Name: "TZNAME", Value: "STD"},
					),
					ical.DaylightObservance("19700329T020000", "+0100", "+0200",
						ical.Property{Name: "RDATE", Value: "20260329T020000"},
						ical.Property{Name: "TZNAME", Value: "DST"},
					),
				},
			},
		},
		{
			name: "negative-dst",
			tz:   ical.NegativeDSTTimezone("Test/NegativeDST", "+0100", "+0000"),
		},
	}

	for _, probe := range probes {
		uid := fmt.Sprintf("strict-vtz-struct-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
		event := strictVTimezoneEvent(uid, probe.tz.TZID, "20260601T100000", "20260601T110000")
		body := strictVTimezoneCalendar(probe.tz, event)
		path, err := strictVTimezonePutObject(ctx, t, calendar, "struct-"+probe.name, body)
		if err != nil {
			return fmt.Errorf("%s: PUT: %w", probe.name, err)
		}
		got, _, ok := strictGET(ctx, t, path)
		if !ok {
			return fmt.Errorf("%s: GET failed", probe.name)
		}
		if !ical.EqualUnordered(body, got) {
			t.Errorf("%s: round-trip mismatch", probe.name)
		}
		if gotTZID := ical.ExtractTZID(got); gotTZID != probe.tz.TZID {
			t.Errorf("%s: extracted TZID = %q, want %q", probe.name, gotTZID, probe.tz.TZID)
		}
	}

	unrefTZ := ical.FixedOffsetTimezone("Test/Unreferenced", "+0730")
	unrefUID := fmt.Sprintf("strict-vtz-unref-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	unrefEvent := ical.Component("VEVENT", []ical.Property{
		{Name: "UID", Value: unrefUID},
		{Name: "DTSTAMP", Value: "20260101T000000Z"},
		{Name: "DTSTART", Value: "20260601T100000Z"},
		{Name: "DTEND", Value: "20260601T110000Z"},
		{Name: "SUMMARY", Value: "Event without TZID reference"},
	})
	unrefBody := strictVTimezoneCalendar(unrefTZ, unrefEvent)
	unrefPath, err := strictVTimezonePutObject(ctx, t, calendar, "struct-unreferenced", unrefBody)
	if err != nil {
		return fmt.Errorf("unreferenced: PUT: %w", err)
	}
	gotUnref, _, ok := strictGET(ctx, t, unrefPath)
	if !ok {
		return fmt.Errorf("unreferenced: GET failed")
	}
	if !ical.EqualUnordered(unrefBody, gotUnref) {
		t.Errorf("unreferenced: VTIMEZONE not referenced by any event was not preserved in round-trip")
	}
	if gotTZID := ical.ExtractTZID(gotUnref); gotTZID != "Test/Unreferenced" {
		t.Errorf("unreferenced: extracted TZID = %q, want %q", gotTZID, "Test/Unreferenced")
	}
	return nil
}

func strictRunVTimezoneRequiredProperties(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-required"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-required", "VEVENT"); err != nil {
		return err
	}

	validTZ := ical.FixedOffsetTimezone("Test/Valid", "+0000")
	validUID := fmt.Sprintf("strict-vtz-valid-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	validEvent := strictVTimezoneEvent(validUID, "Test/Valid", "20260601T100000", "20260601T110000")
	validBody := strictVTimezoneCalendar(validTZ, validEvent)
	validPath := calendar + "/valid-control.ics"
	if err := t.Fixtures.PUT(ctx, validPath, "text/calendar; charset=utf-8", validBody); err != nil {
		return fmt.Errorf("valid control PUT: %w", err)
	}

	probes := []struct {
		name string
		body []byte
	}{
		{
			name: "missing-tzid",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-1@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "no-observance",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/NoObs\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-2@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "standard-missing-dtstart",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/NoDTStart\r\n" +
				"BEGIN:STANDARD\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-3@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "standard-missing-offsetfrom",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/NoOffsetFrom\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-4@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "standard-missing-offsetto",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/NoOffsetTo\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-5@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "daylight-missing-dtstart",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/DaylightNoDTStart\r\n" +
				"BEGIN:DAYLIGHT\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0100\r\nEND:DAYLIGHT\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-6@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "daylight-missing-offsetfrom",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/DaylightNoOffsetFrom\r\n" +
				"BEGIN:DAYLIGHT\r\nDTSTART:19700329T020000\r\nTZOFFSETTO:+0100\r\nEND:DAYLIGHT\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-7@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "daylight-missing-offsetto",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/DaylightNoOffsetTo\r\n" +
				"BEGIN:DAYLIGHT\r\nDTSTART:19700329T020000\r\nTZOFFSETFROM:+0000\r\nEND:DAYLIGHT\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-8@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
	}

	for i, probe := range probes {
		path := fmt.Sprintf("%s/invalid-%d.ics", calendar, i)
		t.Fixtures.Track(path)
		resp, err := t.Fixtures.Request(ctx, "PUT", path, probe.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return fmt.Errorf("%s: %w", probe.name, err)
		}
		strictVTimezoneExpectInvalidObject(t, probe.name, resp.Status, resp.Body)
	}
	return nil
}

func strictRunVTimezoneOffsetFormats(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-offsets"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-offsets", "VEVENT"); err != nil {
		return err
	}

	validOffsets := []string{"+0000", "-0000", "+0100", "-0500", "+0530", "-0330", "+2359", "-2359", "+000030", "-000030", "+052730", "-033015"}
	for i, offset := range validOffsets {
		tzid := fmt.Sprintf("Test/Offset-%d", i)
		tz := ical.FixedOffsetTimezone(tzid, offset)
		uid := fmt.Sprintf("strict-vtz-offset-%d-%x@caldavtest.local", i, t.Fixtures.RNG().Uint64())
		event := strictVTimezoneEvent(uid, tzid, "20260601T100000", "20260601T110000")
		body := strictVTimezoneCalendar(tz, event)
		path := fmt.Sprintf("%s/valid-offset-%d.ics", calendar, i)
		if err := t.Fixtures.PUT(ctx, path, "text/calendar; charset=utf-8", body); err != nil {
			return fmt.Errorf("valid offset %s: %w", offset, err)
		}
	}

	invalidOffsets := []struct {
		name   string
		offset string
	}{
		{"missing-sign", "0500"},
		{"too-short", "+500"},
		{"too-long", "+05000"},
		{"colon-separator", "+05:00"},
		{"non-digit", "+0a00"},
		{"hours-over-23", "+2400"},
		{"minutes-over-59", "+0060"},
		{"seconds-over-59", "+000060"},
		{"space-in-value", "+05 00"},
	}
	for i, probe := range invalidOffsets {
		tzid := fmt.Sprintf("Test/BadOffset-%d", i)
		tz := ical.FixedOffsetTimezone(tzid, probe.offset)
		uid := fmt.Sprintf("strict-vtz-badoffset-%d-%x@caldavtest.local", i, t.Fixtures.RNG().Uint64())
		event := strictVTimezoneEvent(uid, tzid, "20260601T100000", "20260601T110000")
		body := strictVTimezoneCalendar(tz, event)
		path := fmt.Sprintf("%s/invalid-offset-%d.ics", calendar, i)
		t.Fixtures.Track(path)
		resp, err := t.Fixtures.Request(ctx, "PUT", path, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return fmt.Errorf("%s: %w", probe.name, err)
		}
		strictVTimezoneExpectInvalidObject(t, "invalid offset "+probe.name, resp.Status, resp.Body)
	}
	return nil
}

func strictRunVTimezoneObservanceRules(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-rules"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-rules", "VEVENT"); err != nil {
		return err
	}

	probes := []struct {
		name string
		tz   ical.Timezone
	}{
		{
			name: "rrule-yearly-bymonth-byday",
			tz: ical.Timezone{
				TZID: "Test/RRuleYearly",
				Observances: []ical.Observance{
					ical.StandardObservance("19701025T030000", "+0200", "+0100",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU"},
						ical.Property{Name: "TZNAME", Value: "CET"},
					),
					ical.DaylightObservance("19700329T020000", "+0100", "+0200",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=-1SU"},
						ical.Property{Name: "TZNAME", Value: "CEST"},
					),
				},
			},
		},
		{
			name: "rrule-with-until",
			tz: ical.Timezone{
				TZID: "Test/RRuleUntil",
				Observances: []ical.Observance{
					ical.StandardObservance("19671029T020000", "-0400", "-0500",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU;UNTIL=20061029T060000Z"},
						ical.Property{Name: "TZNAME", Value: "EST"},
					),
					ical.StandardObservance("20071104T020000", "-0400", "-0500",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=11;BYDAY=1SU"},
						ical.Property{Name: "TZNAME", Value: "EST"},
					),
					ical.DaylightObservance("19870405T020000", "-0500", "-0400",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=4;BYDAY=1SU;UNTIL=20060402T070000Z"},
						ical.Property{Name: "TZNAME", Value: "EDT"},
					),
					ical.DaylightObservance("20070311T020000", "-0500", "-0400",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=3;BYDAY=2SU"},
						ical.Property{Name: "TZNAME", Value: "EDT"},
					),
				},
			},
		},
		{
			name: "rdate-single",
			tz: ical.Timezone{
				TZID: "Test/RDateSingle",
				Observances: []ical.Observance{
					ical.StandardObservance("19701101T020000", "+0200", "+0100",
						ical.Property{Name: "RDATE", Value: "20261025T030000"},
						ical.Property{Name: "TZNAME", Value: "STD"},
					),
					ical.DaylightObservance("19700329T020000", "+0100", "+0200",
						ical.Property{Name: "RDATE", Value: "20260329T020000"},
						ical.Property{Name: "TZNAME", Value: "DST"},
					),
				},
			},
		},
		{
			name: "rdate-multiple",
			tz: ical.Timezone{
				TZID: "Test/RDateMulti",
				Observances: []ical.Observance{
					ical.DaylightObservance("19740106T020000", "-0500", "-0400",
						ical.Property{Name: "RDATE", Value: "19750223T020000"},
						ical.Property{Name: "TZNAME", Value: "EDT"},
					),
					ical.StandardObservance("19701101T020000", "-0400", "-0500",
						ical.Property{Name: "RDATE", Value: "19741027T020000,19751026T020000"},
						ical.Property{Name: "TZNAME", Value: "EST"},
					),
				},
			},
		},
		{
			name: "rrule-and-rdate-combined",
			tz: ical.Timezone{
				TZID: "Test/Combined",
				Observances: []ical.Observance{
					ical.StandardObservance("19701025T030000", "+0200", "+0100",
						ical.Property{Name: "RRULE", Value: "FREQ=YEARLY;BYMONTH=10;BYDAY=-1SU"},
						ical.Property{Name: "RDATE", Value: "19701025T030000"},
						ical.Property{Name: "TZNAME", Value: "CET"},
					),
				},
			},
		},
	}

	for _, probe := range probes {
		uid := fmt.Sprintf("strict-vtz-rules-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
		event := strictVTimezoneEvent(uid, probe.tz.TZID, "20260601T100000", "20260601T110000")
		body := strictVTimezoneCalendar(probe.tz, event)
		path, err := strictVTimezonePutObject(ctx, t, calendar, "rules-"+probe.name, body)
		if err != nil {
			return fmt.Errorf("%s: PUT: %w", probe.name, err)
		}
		got, _, ok := strictGET(ctx, t, path)
		if !ok {
			return fmt.Errorf("%s: GET failed", probe.name)
		}
		if !ical.EqualUnordered(body, got) {
			t.Errorf("%s: round-trip mismatch", probe.name)
		}
		for _, obs := range probe.tz.Observances {
			for _, prop := range obs.Properties {
				if prop.Name == "RRULE" || prop.Name == "RDATE" {
					if !strings.Contains(string(got), prop.Name+":"+prop.Value) {
						t.Errorf("%s: %s:%s not preserved in round-trip", probe.name, prop.Name, prop.Value)
					}
				}
			}
		}
	}
	return nil
}

func strictRunVTimezoneTZIDResolution(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-tzid"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-tzid", "VEVENT"); err != nil {
		return err
	}

	tz := ical.FixedOffsetTimezone("Test/SharedZone", "+0545")

	uid1 := fmt.Sprintf("strict-vtz-shared-1-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event1 := strictVTimezoneEvent(uid1, "Test/SharedZone", "20260601T100000", "20260601T110000")
	body1 := strictVTimezoneCalendar(tz, event1)
	path1, err := strictVTimezonePutObject(ctx, t, calendar, "shared-1", body1)
	if err != nil {
		return err
	}

	uid2 := fmt.Sprintf("strict-vtz-shared-2-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event2 := strictVTimezoneEvent(uid2, "Test/SharedZone", "20260601T120000", "20260601T130000")
	body2 := strictVTimezoneCalendar(tz, event2)
	path2, err := strictVTimezonePutObject(ctx, t, calendar, "shared-2", body2)
	if err != nil {
		return err
	}

	queries := []struct {
		label string
		start string
		end   string
		want  []string
	}{
		{
			label: "first event at +0545 (04:15Z-05:15Z)",
			start: "20260601T041500Z",
			end:   "20260601T051500Z",
			want:  []string{path1},
		},
		{
			label: "second event at +0545 (06:15Z-07:15Z)",
			start: "20260601T061500Z",
			end:   "20260601T071500Z",
			want:  []string{path2},
		},
		{
			label: "both events in wide range",
			start: "20260601T000000Z",
			end:   "20260602T000000Z",
			want:  []string{path1, path2},
		},
		{
			label: "neither event at wrong offset (10:00Z-11:00Z)",
			start: "20260601T100000Z",
			end:   "20260601T110000Z",
			want:  nil,
		},
	}

	for _, q := range queries {
		body := strictTemporalQueryBody(q.start, q.end, "")
		wantPaths := make([]string, 0, len(q.want))
		for _, p := range q.want {
			wantPaths = append(wantPaths, "/"+strings.TrimPrefix(p, "/"))
		}
		if _, err := strictCalendarQueryResponses(ctx, t, calendar, q.label, body, wantPaths); err != nil {
			return err
		}
	}
	return nil
}

func strictRunVTimezoneNoNameCaching(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-nocache"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-nocache", "VEVENT"); err != nil {
		return err
	}

	tzA := ical.FixedOffsetTimezone("Test/SameName", "+0000")
	uidA := fmt.Sprintf("strict-vtz-cache-a-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	eventA := strictVTimezoneEvent(uidA, "Test/SameName", "20260601T100000", "20260601T110000")
	bodyA := strictVTimezoneCalendar(tzA, eventA)
	pathA, err := strictVTimezonePutObject(ctx, t, calendar, "cache-a", bodyA)
	if err != nil {
		return err
	}

	tzB := ical.FixedOffsetTimezone("Test/SameName", "+0600")
	uidB := fmt.Sprintf("strict-vtz-cache-b-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	eventB := strictVTimezoneEvent(uidB, "Test/SameName", "20260601T100000", "20260601T110000")
	bodyB := strictVTimezoneCalendar(tzB, eventB)
	pathB, err := strictVTimezonePutObject(ctx, t, calendar, "cache-b", bodyB)
	if err != nil {
		return err
	}

	queries := []struct {
		label string
		start string
		end   string
		want  []string
	}{
		{
			label: "object A at +0000 (10:00Z-11:00Z)",
			start: "20260601T100000Z",
			end:   "20260601T110000Z",
			want:  []string{pathA},
		},
		{
			label: "object B at +0600 (04:00Z-05:00Z)",
			start: "20260601T040000Z",
			end:   "20260601T050000Z",
			want:  []string{pathB},
		},
		{
			label: "object A must NOT match at +0600 interpretive range",
			start: "20260601T040000Z",
			end:   "20260601T050000Z",
			want:  []string{pathB},
		},
		{
			label: "object B must NOT match at +0000 interpretive range",
			start: "20260601T100000Z",
			end:   "20260601T110000Z",
			want:  []string{pathA},
		},
	}

	for _, q := range queries {
		body := strictTemporalQueryBody(q.start, q.end, "")
		wantPaths := make([]string, 0, len(q.want))
		for _, p := range q.want {
			wantPaths = append(wantPaths, "/"+strings.TrimPrefix(p, "/"))
		}
		if _, err := strictCalendarQueryResponses(ctx, t, calendar, q.label, body, wantPaths); err != nil {
			return err
		}
	}
	return nil
}

func strictRunVTimezoneNoNameAssumptions(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-noassume"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-noassume", "VEVENT"); err != nil {
		return err
	}

	tz := ical.FixedOffsetTimezone("America/New_York", "+0930")
	uid := fmt.Sprintf("strict-vtz-noassume-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event := strictVTimezoneEvent(uid, "America/New_York", "20260601T100000", "20260601T110000")
	body := strictVTimezoneCalendar(tz, event)
	path, err := strictVTimezonePutObject(ctx, t, calendar, "fake-newyork", body)
	if err != nil {
		return err
	}

	queries := []struct {
		label string
		start string
		end   string
		want  []string
	}{
		{
			label: "event at defined +0930 (00:30Z-01:30Z)",
			start: "20260601T003000Z",
			end:   "20260601T013000Z",
			want:  []string{path},
		},
		{
			label: "event must NOT match at real New York -0400 (14:00Z-15:00Z)",
			start: "20260601T140000Z",
			end:   "20260601T150000Z",
			want:  nil,
		},
		{
			label: "event must NOT match at real New York -0500 (15:00Z-16:00Z)",
			start: "20260601T150000Z",
			end:   "20260601T160000Z",
			want:  nil,
		},
	}

	for _, q := range queries {
		body := strictTemporalQueryBody(q.start, q.end, "")
		wantPaths := make([]string, 0, len(q.want))
		for _, p := range q.want {
			wantPaths = append(wantPaths, "/"+strings.TrimPrefix(p, "/"))
		}
		if _, err := strictCalendarQueryResponses(ctx, t, calendar, q.label, body, wantPaths); err != nil {
			return err
		}
	}
	return nil
}

func strictRunVTimezoneInvalidObservance(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-invalidobs"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-invalidobs", "VEVENT"); err != nil {
		return err
	}

	validTZ := ical.FixedOffsetTimezone("Test/ValidControl", "+0000")
	validUID := fmt.Sprintf("strict-vtz-obs-valid-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	validEvent := strictVTimezoneEvent(validUID, "Test/ValidControl", "20260601T100000", "20260601T110000")
	validBody := strictVTimezoneCalendar(validTZ, validEvent)
	validPath := calendar + "/valid-obs-control.ics"
	if err := t.Fixtures.PUT(ctx, validPath, "text/calendar; charset=utf-8", validBody); err != nil {
		return fmt.Errorf("valid control PUT: %w", err)
	}

	probes := []struct {
		name string
		body []byte
	}{
		{
			name: "rrule-invalid-freq",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/BadFreq\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19701101T020000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nRRULE:FREQ=INVALID\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-obs-1@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "rdate-malformed",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/BadRDate\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19701101T020000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nRDATE:not-a-date\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-obs-2@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "observance-dtstart-malformed",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/BadDTStart\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:not-a-date\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-obs-3@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
	}

	for i, probe := range probes {
		path := fmt.Sprintf("%s/invalid-obs-%d.ics", calendar, i)
		t.Fixtures.Track(path)
		resp, err := t.Fixtures.Request(ctx, "PUT", path, probe.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return fmt.Errorf("%s: %w", probe.name, err)
		}
		strictVTimezoneExpectInvalidObject(t, probe.name, resp.Status, resp.Body)
	}
	return nil
}

func strictRunVTimezoneMultipleTimezones(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-multi"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-multi", "VEVENT"); err != nil {
		return err
	}

	tzA := ical.FixedOffsetTimezone("Test/Multi/A", "+0200")
	tzB := ical.FixedOffsetTimezone("Test/Multi/B", "-0500")

	uid1 := fmt.Sprintf("strict-vtz-multi-1-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event1 := strictVTimezoneEvent(uid1, "Test/Multi/A", "20260601T100000", "20260601T110000")
	uid2 := fmt.Sprintf("strict-vtz-multi-2-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event2 := strictVTimezoneEvent(uid2, "Test/Multi/B", "20260601T100000", "20260601T110000")

	body := ical.CalendarWithTimezones([]ical.Timezone{tzA, tzB}, event1, event2)
	path, err := strictVTimezonePutObject(ctx, t, calendar, "multi-zone", body)
	if err != nil {
		return err
	}

	got, _, ok := strictGET(ctx, t, path)
	if !ok {
		return fmt.Errorf("GET failed")
	}
	if !ical.EqualUnordered(body, got) {
		t.Errorf("multiple VTIMEZONEs: round-trip mismatch")
	}
	if count := ical.CountComponents(got, "VTIMEZONE"); count != 2 {
		t.Errorf("multiple VTIMEZONEs: got %d VTIMEZONE components after round-trip, want 2", count)
	}

	queries := []struct {
		label string
		start string
		end   string
		want  []string
	}{
		{
			label: "event A at +0200 (08:00Z-09:00Z)",
			start: "20260601T080000Z",
			end:   "20260601T090000Z",
			want:  []string{path},
		},
		{
			label: "event B at -0500 (15:00Z-16:00Z)",
			start: "20260601T150000Z",
			end:   "20260601T160000Z",
			want:  []string{path},
		},
		{
			label: "neither at wrong offset (10:00Z-11:00Z)",
			start: "20260601T100000Z",
			end:   "20260601T110000Z",
			want:  nil,
		},
	}

	for _, q := range queries {
		queryBody := strictTemporalQueryBody(q.start, q.end, "")
		wantPaths := make([]string, 0, len(q.want))
		for _, p := range q.want {
			wantPaths = append(wantPaths, "/"+strings.TrimPrefix(p, "/"))
		}
		if _, err := strictCalendarQueryResponses(ctx, t, calendar, q.label, queryBody, wantPaths); err != nil {
			return err
		}
	}
	return nil
}

func strictRunVTimezoneRecurrenceIDEXDATE(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-recuid"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-recuid", "VEVENT"); err != nil {
		return err
	}

	tz := ical.FixedOffsetTimezone("Test/Recurrence", "+0200")
	uid := fmt.Sprintf("strict-vtz-recuid-%x@caldavtest.local", t.Fixtures.RNG().Uint64())

	master := ical.Component("VEVENT", []ical.Property{
		{Name: "UID", Value: uid},
		{Name: "DTSTAMP", Value: "20260101T000000Z"},
		{Name: "DTSTART", Params: "TZID=Test/Recurrence", Value: "20260601T100000"},
		{Name: "DTEND", Params: "TZID=Test/Recurrence", Value: "20260601T110000"},
		{Name: "RRULE", Value: "FREQ=DAILY;COUNT=3"},
		{Name: "EXDATE", Params: "TZID=Test/Recurrence", Value: "20260603T100000"},
		{Name: "SUMMARY", Value: "Recurring master"},
	})
	override := ical.Component("VEVENT", []ical.Property{
		{Name: "UID", Value: uid},
		{Name: "DTSTAMP", Value: "20260101T000000Z"},
		{Name: "RECURRENCE-ID", Params: "TZID=Test/Recurrence", Value: "20260602T100000"},
		{Name: "DTSTART", Params: "TZID=Test/Recurrence", Value: "20260602T140000"},
		{Name: "DTEND", Params: "TZID=Test/Recurrence", Value: "20260602T150000"},
		{Name: "SUMMARY", Value: "Override at 14:00"},
	})

	body := ical.CalendarWithTimezone(tz, master, override)
	path, err := strictVTimezonePutObject(ctx, t, calendar, "recurrence-tzid", body)
	if err != nil {
		return err
	}

	got, _, ok := strictGET(ctx, t, path)
	if !ok {
		return fmt.Errorf("GET failed")
	}
	if !ical.EqualUnordered(body, got) {
		t.Errorf("RECURRENCE-ID/EXDATE TZID: round-trip mismatch")
	}

	queries := []struct {
		label string
		start string
		end   string
		want  []string
	}{
		{
			label: "first instance at +0200 (08:00Z-09:00Z)",
			start: "20260601T080000Z",
			end:   "20260601T090000Z",
			want:  []string{path},
		},
		{
			label: "override instance at 14:00 +0200 (12:00Z-13:00Z)",
			start: "20260602T120000Z",
			end:   "20260602T130000Z",
			want:  []string{path},
		},
		{
			label: "original 10:00 slot on day 2 is overridden (08:00Z-09:00Z)",
			start: "20260602T080000Z",
			end:   "20260602T090000Z",
			want:  nil,
		},
		{
			label: "excluded instance on day 3 (08:00Z-09:00Z)",
			start: "20260603T080000Z",
			end:   "20260603T090000Z",
			want:  nil,
		},
	}

	for _, q := range queries {
		queryBody := strictTemporalQueryBody(q.start, q.end, "")
		wantPaths := make([]string, 0, len(q.want))
		for _, p := range q.want {
			wantPaths = append(wantPaths, "/"+strings.TrimPrefix(p, "/"))
		}
		if _, err := strictCalendarQueryResponses(ctx, t, calendar, q.label, queryBody, wantPaths); err != nil {
			return err
		}
	}
	return nil
}

func strictRunVTimezoneSubMinuteOffset(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-submin"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-submin", "VEVENT"); err != nil {
		return err
	}

	tz := ical.FixedOffsetTimezone("Test/SubMinute", "+052730")
	uid := fmt.Sprintf("strict-vtz-submin-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event := strictVTimezoneEvent(uid, "Test/SubMinute", "20260601T100000", "20260601T110000")
	body := strictVTimezoneCalendar(tz, event)
	path, err := strictVTimezonePutObject(ctx, t, calendar, "subminute", body)
	if err != nil {
		return err
	}

	queries := []struct {
		label string
		start string
		end   string
		want  []string
	}{
		{
			label: "event at exact +052730 (04:32:30Z-05:32:30Z)",
			start: "20260601T043230Z",
			end:   "20260601T053230Z",
			want:  []string{path},
		},
		{
			label: "30-second window at event start detects truncation (04:32:30Z-04:33:00Z)",
			start: "20260601T043230Z",
			end:   "20260601T043300Z",
			want:  []string{path},
		},
		{
			label: "30-second window at event end detects truncation (05:32:30Z-05:33:00Z)",
			start: "20260601T053230Z",
			end:   "20260601T053300Z",
			want:  nil,
		},
		{
			label: "event must NOT match at wrong hour (06:32:30Z-07:32:30Z)",
			start: "20260601T063230Z",
			end:   "20260601T073230Z",
			want:  nil,
		},
	}

	for _, q := range queries {
		queryBody := strictTemporalQueryBody(q.start, q.end, "")
		wantPaths := make([]string, 0, len(q.want))
		for _, p := range q.want {
			wantPaths = append(wantPaths, "/"+strings.TrimPrefix(p, "/"))
		}
		if _, err := strictCalendarQueryResponses(ctx, t, calendar, q.label, queryBody, wantPaths); err != nil {
			return err
		}
	}
	return nil
}

func strictRunVTimezoneCaseSensitivity(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-case"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-case", "VEVENT"); err != nil {
		return err
	}

	probes := []struct {
		name string
		tzid string
	}{
		{name: "uppercase", tzid: "Test/Case"},
		{name: "lowercase", tzid: "test/case"},
		{name: "mixedcase", tzid: "Test/Case"},
	}

	for _, probe := range probes {
		tz := ical.FixedOffsetTimezone(probe.tzid, "+0230")
		uid := fmt.Sprintf("strict-vtz-case-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
		event := strictVTimezoneEvent(uid, probe.tzid, "20260601T100000", "20260601T110000")
		body := strictVTimezoneCalendar(tz, event)
		path, err := strictVTimezonePutObject(ctx, t, calendar, "case-"+probe.name, body)
		if err != nil {
			return fmt.Errorf("%s: PUT: %w", probe.name, err)
		}
		got, _, ok := strictGET(ctx, t, path)
		if !ok {
			return fmt.Errorf("%s: GET failed", probe.name)
		}
		if !ical.EqualUnordered(body, got) {
			t.Errorf("%s: round-trip mismatch for TZID %q", probe.name, probe.tzid)
		}
		if gotTZID := ical.ExtractTZID(got); gotTZID != probe.tzid {
			t.Errorf("%s: TZID case changed: got %q, want %q (servers must preserve TZID case)", probe.name, gotTZID, probe.tzid)
		}
	}
	return nil
}

func strictRunVTimezoneNegativeDST(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-negdst"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-negdst", "VEVENT"); err != nil {
		return err
	}

	tz := ical.NegativeDSTTimezone("Test/Ireland", "+0100", "+0000")
	uid := fmt.Sprintf("strict-vtz-negdst-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event := strictVTimezoneEvent(uid, "Test/Ireland", "20260715T100000", "20260715T110000")
	body := strictVTimezoneCalendar(tz, event)
	path, err := strictVTimezonePutObject(ctx, t, calendar, "negdst", body)
	if err != nil {
		return err
	}

	got, _, ok := strictGET(ctx, t, path)
	if !ok {
		return fmt.Errorf("GET failed")
	}
	if !ical.EqualUnordered(body, got) {
		t.Errorf("negative DST: round-trip mismatch")
	}

	for _, line := range ical.Unfold(string(got)) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "TZOFFSETTO:") {
			value := strings.TrimSpace(trimmed[len("TZOFFSETTO:"):])
			if value != "+0100" && value != "+0000" {
				t.Errorf("negative DST: unexpected TZOFFSETTO %q after round-trip", value)
			}
		}
	}
	return nil
}

func strictRunVTimezoneObservanceDTSTARTFormat(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-obsdtstart"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-obsdtstart", "VEVENT"); err != nil {
		return err
	}

	validTZ := ical.FixedOffsetTimezone("Test/ValidObsDTStart", "+0000")
	validUID := fmt.Sprintf("strict-vtz-obsdt-valid-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	validEvent := strictVTimezoneEvent(validUID, "Test/ValidObsDTStart", "20260601T100000", "20260601T110000")
	validBody := strictVTimezoneCalendar(validTZ, validEvent)
	validPath := calendar + "/valid-obsdt-control.ics"
	if err := t.Fixtures.PUT(ctx, validPath, "text/calendar; charset=utf-8", validBody); err != nil {
		return fmt.Errorf("valid control PUT: %w", err)
	}

	probes := []struct {
		name string
		body []byte
	}{
		{
			name: "observance-dtstart-utc-z-suffix",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/ObsUTC\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000Z\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-obsdt-1@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "observance-dtstart-with-tzid-param",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/ObsTZID\r\n" +
				"BEGIN:STANDARD\r\nDTSTART;TZID=Test/ObsTZID:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-obsdt-2@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "observance-dtstart-date-only",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/ObsDate\r\n" +
				"BEGIN:STANDARD\r\nDTSTART;VALUE=DATE:19700101\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-obsdt-3@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
	}

	for i, probe := range probes {
		path := fmt.Sprintf("%s/invalid-obsdt-%d.ics", calendar, i)
		t.Fixtures.Track(path)
		resp, err := t.Fixtures.Request(ctx, "PUT", path, probe.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return fmt.Errorf("%s: %w", probe.name, err)
		}
		strictVTimezoneExpectInvalidObject(t, probe.name, resp.Status, resp.Body)
	}
	return nil
}

func strictRunVTimezoneSpecialCharTZID(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-special"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-special", "VEVENT"); err != nil {
		return err
	}

	probes := []struct {
		name       string
		tzid       string
		paramValue string
	}{
		{
			name:       "semicolon-in-tzid",
			tzid:       "Test/Zone;WithSemicolon",
			paramValue: `"Test/Zone;WithSemicolon"`,
		},
		{
			name:       "colon-in-tzid",
			tzid:       "Test/Zone:WithColon",
			paramValue: `"Test/Zone:WithColon"`,
		},
		{
			name:       "comma-in-tzid",
			tzid:       "Test/Zone,WithComma",
			paramValue: `"Test/Zone,WithComma"`,
		},
		{
			name:       "space-in-tzid",
			tzid:       "Test/Zone With Space",
			paramValue: `"Test/Zone With Space"`,
		},
	}

	for _, probe := range probes {
		tz := ical.FixedOffsetTimezone(probe.tzid, "+0230")
		uid := fmt.Sprintf("strict-vtz-special-%s-%x@caldavtest.local", probe.name, t.Fixtures.RNG().Uint64())
		event := ical.Component("VEVENT", []ical.Property{
			{Name: "UID", Value: uid},
			{Name: "DTSTAMP", Value: "20260101T000000Z"},
			{Name: "DTSTART", Params: "TZID=" + probe.paramValue, Value: "20260601T100000"},
			{Name: "DTEND", Params: "TZID=" + probe.paramValue, Value: "20260601T110000"},
			{Name: "SUMMARY", Value: "Special char TZID " + probe.name},
		})
		body := strictVTimezoneCalendar(tz, event)
		path, err := strictVTimezonePutObject(ctx, t, calendar, "special-"+probe.name, body)
		if err != nil {
			return fmt.Errorf("%s: PUT: %w", probe.name, err)
		}
		got, _, ok := strictGET(ctx, t, path)
		if !ok {
			return fmt.Errorf("%s: GET failed", probe.name)
		}
		if !ical.EqualUnordered(body, got) {
			t.Errorf("%s: round-trip mismatch for TZID %q", probe.name, probe.tzid)
		}
	}
	return nil
}

func strictRunVTimezoneEmptyTZID(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-emptytzid"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-emptytzid", "VEVENT"); err != nil {
		return err
	}

	validTZ := ical.FixedOffsetTimezone("Test/ValidEmpty", "+0000")
	validUID := fmt.Sprintf("strict-vtz-empty-valid-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	validEvent := strictVTimezoneEvent(validUID, "Test/ValidEmpty", "20260601T100000", "20260601T110000")
	validBody := strictVTimezoneCalendar(validTZ, validEvent)
	validPath := calendar + "/valid-empty-control.ics"
	if err := t.Fixtures.PUT(ctx, validPath, "text/calendar; charset=utf-8", validBody); err != nil {
		return fmt.Errorf("valid control PUT: %w", err)
	}

	probes := []struct {
		name string
		body []byte
	}{
		{
			name: "empty-tzid-property",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-empty-1@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "whitespace-tzid-property",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:   \r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-empty-2@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "empty-tzid-parameter",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/EmptyParam\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-empty-3@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART;TZID=\"\":20260601T100000\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
	}

	for i, probe := range probes {
		path := fmt.Sprintf("%s/invalid-empty-%d.ics", calendar, i)
		t.Fixtures.Track(path)
		resp, err := t.Fixtures.Request(ctx, "PUT", path, probe.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return fmt.Errorf("%s: %w", probe.name, err)
		}
		strictVTimezoneExpectInvalidObject(t, probe.name, resp.Status, resp.Body)
	}
	return nil
}

func strictRunVTimezoneDTSTAMPTZID(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-dtstamp"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-dtstamp", "VEVENT"); err != nil {
		return err
	}

	validTZ := ical.FixedOffsetTimezone("Test/ValidDTSTAMP", "+0000")
	validUID := fmt.Sprintf("strict-vtz-dtstamp-valid-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	validEvent := strictVTimezoneEvent(validUID, "Test/ValidDTSTAMP", "20260601T100000", "20260601T110000")
	validBody := strictVTimezoneCalendar(validTZ, validEvent)
	validPath := calendar + "/valid-dtstamp-control.ics"
	if err := t.Fixtures.PUT(ctx, validPath, "text/calendar; charset=utf-8", validBody); err != nil {
		return fmt.Errorf("valid control PUT: %w", err)
	}

	probes := []struct {
		name string
		body []byte
	}{
		{
			name: "dtstamp-with-tzid-param",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/DTSTAMPZone\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-dtstamp-1@caldavtest.local\r\nDTSTAMP;TZID=Test/DTSTAMPZone:20260101T000000\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
		{
			name: "dtstamp-without-utc-marker",
			body: []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
				"BEGIN:VTIMEZONE\r\nTZID:Test/DTSTAMPNoZ\r\n" +
				"BEGIN:STANDARD\r\nDTSTART:19700101T000000\r\nTZOFFSETFROM:+0000\r\nTZOFFSETTO:+0000\r\nEND:STANDARD\r\n" +
				"END:VTIMEZONE\r\n" +
				"BEGIN:VEVENT\r\nUID:invalid-dtstamp-2@caldavtest.local\r\nDTSTAMP:20260101T000000\r\nDTSTART:20260601T100000Z\r\nEND:VEVENT\r\n" +
				"END:VCALENDAR\r\n"),
		},
	}

	for i, probe := range probes {
		path := fmt.Sprintf("%s/invalid-dtstamp-%d.ics", calendar, i)
		t.Fixtures.Track(path)
		resp, err := t.Fixtures.Request(ctx, "PUT", path, probe.body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
		if err != nil {
			return fmt.Errorf("%s: %w", probe.name, err)
		}
		strictVTimezoneExpectInvalidObject(t, probe.name, resp.Status, resp.Body)
	}
	return nil
}

func strictRunVTimezoneCalendarTimezonePrecedence(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-vtz-precedence"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-vtz-precedence", "VEVENT"); err != nil {
		return err
	}

	calTZ := ical.FixedOffsetTimezone("Test/CalendarZone", "+0300")
	calTZDoc := ical.CalendarWithTimezone(calTZ)
	resp, err := strictWriteCalendarTimezone(ctx, t, calendar, string(calTZDoc))
	if err != nil {
		return err
	}
	if err := strictExpectTimezonePatchSuccess(t, "set calendar-timezone", calendar, resp); err != nil {
		t.Notef("calendar-timezone PROPPATCH not supported: %v; skipping precedence test", err)
		return nil
	}

	objTZ := ical.FixedOffsetTimezone("Test/ObjectZone", "+0000")
	uid := fmt.Sprintf("strict-vtz-prec-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	event := strictVTimezoneEvent(uid, "Test/ObjectZone", "20260601T100000", "20260601T110000")
	body := strictVTimezoneCalendar(objTZ, event)
	path, err := strictVTimezonePutObject(ctx, t, calendar, "precedence-object", body)
	if err != nil {
		return err
	}

	queries := []struct {
		label string
		start string
		end   string
		want  []string
	}{
		{
			label: "object VTIMEZONE +0000 wins over calendar-timezone +0300 (10:00Z-11:00Z)",
			start: "20260601T100000Z",
			end:   "20260601T110000Z",
			want:  []string{path},
		},
		{
			label: "must NOT use calendar-timezone +0300 for TZID-referenced event (07:00Z-08:00Z)",
			start: "20260601T070000Z",
			end:   "20260601T080000Z",
			want:  nil,
		},
	}

	for _, q := range queries {
		queryBody := strictTemporalQueryBody(q.start, q.end, "")
		wantPaths := make([]string, 0, len(q.want))
		for _, p := range q.want {
			wantPaths = append(wantPaths, "/"+strings.TrimPrefix(p, "/"))
		}
		if _, err := strictCalendarQueryResponses(ctx, t, calendar, q.label, queryBody, wantPaths); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictVTimezone(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-vtimezone",
		Cases: []harness.Case{
			{
				ID: "20.1-vtimezone-structure-roundtrip", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneStructureRoundtrip,
			},
			{
				ID: "20.2-vtimezone-required-properties", Group: "strict-vtimezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneRequiredProperties,
			},
			{
				ID: "20.3-vtimezone-offset-formats", Group: "strict-vtimezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneOffsetFormats,
			},
			{
				ID: "20.4-vtimezone-observance-rules", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneObservanceRules,
			},
			{
				ID: "20.5-vtimezone-tzid-resolution", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneTZIDResolution,
			},
			{
				ID: "20.6-vtimezone-no-name-caching", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneNoNameCaching,
			},
			{
				ID: "20.7-vtimezone-no-name-assumptions", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneNoNameAssumptions,
			},
			{
				ID: "20.8-vtimezone-invalid-observance", Group: "strict-vtimezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneInvalidObservance,
			},
			{
				ID: "20.9-vtimezone-multiple-timezones", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneMultipleTimezones,
			},
			{
				ID: "20.10-vtimezone-recurrence-id-exdate", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneRecurrenceIDEXDATE,
			},
			{
				ID: "20.11-vtimezone-subminute-offset", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneSubMinuteOffset,
			},
			{
				ID: "20.12-vtimezone-case-sensitivity", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneCaseSensitivity,
			},
			{
				ID: "20.13-vtimezone-negative-dst", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneNegativeDST,
			},
			{
				ID: "20.14-vtimezone-observance-dtstart-format", Group: "strict-vtimezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneObservanceDTSTARTFormat,
			},
			{
				ID: "20.15-vtimezone-special-char-tzid", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneSpecialCharTZID,
			},
			{
				ID: "20.16-vtimezone-empty-tzid", Group: "strict-vtimezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneEmptyTZID,
			},
			{
				ID: "20.17-vtimezone-dtstamp-tzid", Group: "strict-vtimezone", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneDTSTAMPTZID,
			},
			{
				ID: "20.18-vtimezone-calendar-tz-precedence", Group: "strict-vtimezone", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunVTimezoneCalendarTimezonePrecedence,
			},
		},
	})
}
