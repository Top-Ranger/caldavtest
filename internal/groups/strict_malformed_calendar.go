package groups

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictMalformedCalendarProbe struct {
	probe    strictCalendarDataProbe
	category string
}

func strictMalformedCalendarBaseline(uid string) []byte {
	return []byte("BEGIN:VCALENDAR\r\n" +
		"VERSION:2.0\r\n" +
		"PRODID:-//caldavtest//malformed//EN\r\n" +
		"BEGIN:VEVENT\r\n" +
		"UID:" + uid + "\r\n" +
		"DTSTAMP:20260101T000000Z\r\n" +
		"DTSTART:20260601T100000Z\r\n" +
		"DTEND:20260601T110000Z\r\n" +
		"SUMMARY:Valid\\, summary\r\n" +
		"ATTACH;FMTTYPE=application/octet-stream;ENCODING=BASE64;VALUE=BINARY:AAEC/w==\r\n" +
		"END:VEVENT\r\n" +
		"END:VCALENDAR\r\n")
}

func strictMalformedCalendarReplace(body []byte, old, new string) []byte {
	return bytes.Replace(body, []byte(old), []byte(new), 1)
}

func strictMalformedCalendarProbes(uid func(string) string) []strictMalformedCalendarProbe {
	mutations := []struct {
		name     string
		category string
		mutate   func([]byte) []byte
	}{
		{name: "orphan-space", category: "fold/orphan", mutate: func(body []byte) []byte {
			return append([]byte(" orphan\r\n"), body...)
		}},
		{name: "orphan-tab", category: "fold/orphan", mutate: func(body []byte) []byte {
			return append([]byte("\torchphan\r\n"), body...)
		}},
		{name: "bare-lf", category: "line/endings", mutate: func(body []byte) []byte {
			return bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
		}},
		{name: "utf8-standalone", category: "utf8/logical", mutate: func(body []byte) []byte {
			return bytes.Replace(body, []byte("SUMMARY:Valid"), append([]byte("SUMMARY:Valid"), 0xff), 1)
		}},
		{name: "utf8-truncated", category: "utf8/logical", mutate: func(body []byte) []byte {
			return bytes.Replace(body, []byte("SUMMARY:Valid"), append([]byte("SUMMARY:Valid"), 0xe5, 0xae), 1)
		}},
		{name: "escape-trailing", category: "text/escape", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "SUMMARY:Valid\\, summary", "SUMMARY:Trailing\\")
		}},
		{name: "escape-unknown", category: "text/escape", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "SUMMARY:Valid\\, summary", `SUMMARY:Bad\qEscape`)
		}},
		{name: "escape-colon", category: "text/escape", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "SUMMARY:Valid\\, summary", `SUMMARY:Bad\:Colon`)
		}},
		{name: "escape-comma", category: "text/escape", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "SUMMARY:Valid\\, summary", "SUMMARY:Unescaped,comma")
		}},
		{name: "escape-semicolon", category: "text/escape", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "SUMMARY:Valid\\, summary", "SUMMARY:Unescaped;semicolon")
		}},
		{name: "base64-alphabet", category: "base64", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "AAEC/w==", "%%%")
		}},
		{name: "base64-padding", category: "base64", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "AAEC/w==", "A===")
		}},
		{name: "base64-length", category: "base64", mutate: func(body []byte) []byte {
			return strictMalformedCalendarReplace(body, "AAEC/w==", "ABC")
		}},
	}
	probes := make([]strictMalformedCalendarProbe, 0, len(mutations))
	for _, mutation := range mutations {
		baseline := strictMalformedCalendarBaseline(uid(mutation.name))
		body := mutation.mutate(append([]byte(nil), baseline...))
		probes = append(probes, strictMalformedCalendarProbe{probe: strictCalendarDataProbe{name: mutation.name, precondition: "valid-calendar-data", body: body, baseline: baseline}, category: mutation.category})
	}
	return probes
}

func strictMalformedCalendarControl(ctx context.Context, t *harness.T, calendar string, fixture strictPayloadCalendarFixture) error {
	label := "19e.13a valid control " + fixture.name
	path := fixtures.JoinPath(calendar, "control-"+fixture.name+".ics")
	resp, err := strictPutCalendarData(ctx, t, path, fixture.body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" PUT", resp, 200, 201, 204) {
		return fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
	}
	stored, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" GET", stored, 200) {
		return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
	}
	strictPayloadVerifyCalendar(t, label+" semantic GET", stored.Body, fixture)
	return nil
}

func strictRunMalformedCalendar(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-malformed-calendar"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-malformed-calendar", "VEVENT"); err != nil {
		return err
	}
	advertised, present, err := strictCalendarComponents(ctx, t, calendar)
	if err != nil {
		return err
	}
	if present && !advertised["VEVENT"] {
		return fmt.Errorf("calendar fixture does not advertise VEVENT support")
	}
	uid := func(name string) string {
		return fmt.Sprintf("strict-malformed-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	}
	for _, fixture := range strictPayloadCalendarFixtures(uid) {
		if err := strictMalformedCalendarControl(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	for _, probe := range strictMalformedCalendarProbes(uid) {
		if err := strictRunCalendarDataProbe(ctx, t, calendar, probe.probe); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictMalformedCalendar(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-malformed-calendar",
		Cases: []harness.Case{
			{
				ID: "19e.13a-calendar-malformed-payload", Group: "strict-malformed-calendar", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunMalformedCalendar,
			},
		},
	})
}
