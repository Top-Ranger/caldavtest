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
		},
	})
}
