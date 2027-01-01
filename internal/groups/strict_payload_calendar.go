package groups

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPayloadProperty struct {
	component  string
	name       string
	value      string
	parameters map[string]string
}

type strictPayloadCalendarFixture struct {
	name    string
	uid     string
	summary string
	binary  []byte
	body    []byte
}

func strictPayloadCalendarSummary() string {
	return "Project Σ🙂, Room; West\\Path\nSecond line: café 完成 🚀 — " + strings.Repeat("folded semantic text ", 6)
}

func strictPayloadCalendarBinary() []byte {
	value := make([]byte, 96)
	for i := range value {
		value[i] = byte(i*37 + 11)
	}
	return value
}

func strictPayloadEscapeText(value string) string {
	var escaped strings.Builder
	for _, r := range value {
		switch r {
		case '\\':
			escaped.WriteString(`\\`)
		case ';':
			escaped.WriteString(`\;`)
		case ',':
			escaped.WriteString(`\,`)
		case '\n':
			escaped.WriteString(`\n`)
		case '\r':
			escaped.WriteString(`\n`)
		default:
			escaped.WriteRune(r)
		}
	}
	return escaped.String()
}

func strictPayloadFoldLine(line string, first int, contiguous bool) []string {
	if line == "" {
		return []string{""}
	}
	var lines []string
	for len(line) > 0 {
		width := 74
		if len(lines) == 0 {
			width = first
		}
		if width > len(line) {
			width = len(line)
		}
		if contiguous && width < len(line) {
			for width > 0 && !utf8.RuneStart(line[width]) {
				width--
			}
		}
		chunk := line[:width]
		if len(lines) > 0 {
			chunk = " " + chunk
		}
		lines = append(lines, chunk)
		line = line[width:]
	}
	return lines
}

func strictPayloadNewCalendarFixture(name, uid string, splitUTF8 bool) strictPayloadCalendarFixture {
	summary := strictPayloadCalendarSummary()
	binary := strictPayloadCalendarBinary()
	lines := []string{
		"BEGIN:VCALENDAR",
		"VERSION:2.0",
		"PRODID:-//caldavtest//payload//EN",
		"BEGIN:VEVENT",
		"UID:" + uid,
		"DTSTAMP:20260101T000000Z",
		"DTSTART:20260601T100000Z",
		"DTEND:20260601T110000Z",
		"SUMMARY:" + strictPayloadEscapeText(summary),
		"ATTACH;FMTTYPE=application/octet-stream;ENCODING=BASE64;VALUE=BINARY:" + base64.StdEncoding.EncodeToString(binary),
		"END:VEVENT",
		"END:VCALENDAR",
	}
	var folded []string
	for _, line := range lines {
		if splitUTF8 && strings.HasPrefix(line, "SUMMARY:") {
			first := strings.Index(line, "🙂") + 1
			folded = append(folded, strictPayloadFoldLine(line, first, false)...)
			continue
		}
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	return strictPayloadCalendarFixture{name: name, uid: uid, summary: summary, binary: binary, body: []byte(strings.Join(folded, "\r\n") + "\r\n")}
}

func strictPayloadCalendarFixtures(uid func(string) string) []strictPayloadCalendarFixture {
	return []strictPayloadCalendarFixture{
		strictPayloadNewCalendarFixture("folded-semantic", uid("folded-semantic"), false),
		strictPayloadNewCalendarFixture("split-utf8", uid("split-utf8"), true),
	}
}

func strictPayloadLogicalLinesMode(body []byte, xmlNormalized bool) ([][]byte, error) {
	physical := bytes.Split(body, []byte("\r\n"))
	if xmlNormalized {
		normalized := bytes.ReplaceAll(body, []byte("\r\n"), []byte("\n"))
		normalized = bytes.ReplaceAll(normalized, []byte("\r"), []byte("\n"))
		physical = bytes.Split(normalized, []byte("\n"))
	}
	var lines [][]byte
	for i, line := range physical {
		if len(line) == 0 && i == len(physical)-1 {
			continue
		}
		if len(line) > 0 && (line[0] == ' ' || line[0] == '\t') {
			if len(lines) == 0 {
				return nil, fmt.Errorf("orphan continuation line")
			}
			joined := make([]byte, 0, len(lines[len(lines)-1])+len(line)-1)
			joined = append(joined, lines[len(lines)-1]...)
			joined = append(joined, line[1:]...)
			lines[len(lines)-1] = joined
			continue
		}
		if len(line) == 0 {
			return nil, fmt.Errorf("empty content line")
		}
		lines = append(lines, append([]byte(nil), line...))
	}
	return lines, nil
}

func strictPayloadLogicalLines(body []byte) ([][]byte, error) {
	return strictPayloadLogicalLinesMode(body, false)
}

func strictPayloadLogicalLinesXML(body []byte) ([][]byte, error) {
	return strictPayloadLogicalLinesMode(body, true)
}

func strictPayloadParsePropertiesMode(body []byte, xmlNormalized bool) ([]strictPayloadProperty, error) {
	lines, err := strictPayloadLogicalLinesMode(body, xmlNormalized)
	if err != nil {
		return nil, err
	}
	var properties []strictPayloadProperty
	var stack []string
	rootSeen := false
	for _, raw := range lines {
		if !utf8.Valid(raw) {
			return nil, fmt.Errorf("logical content line is not valid UTF-8")
		}
		line := string(raw)
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):]))
			if len(stack) == 0 {
				if rootSeen || name != "VCALENDAR" {
					return nil, fmt.Errorf("invalid VCALENDAR root")
				}
				rootSeen = true
			}
			stack = append(stack, name)
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("END:"):]))
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return nil, fmt.Errorf("mismatched END:%s", name)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		if len(stack) == 0 {
			return nil, fmt.Errorf("property outside a component")
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			return nil, fmt.Errorf("malformed content line %q", line)
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		property := strictPayloadProperty{
			component:  stack[len(stack)-1],
			name:       strings.ToUpper(strings.TrimSpace(nameAndParameters[0])),
			value:      strings.Join(parts[1:], ":"),
			parameters: map[string]string{},
		}
		for _, parameter := range nameAndParameters[1:] {
			name, value, found := strings.Cut(parameter, "=")
			if !found {
				return nil, fmt.Errorf("malformed parameter on %s", property.name)
			}
			property.parameters[strings.ToUpper(strings.TrimSpace(name))] = strings.Trim(strings.TrimSpace(value), `"`)
		}
		properties = append(properties, property)
	}
	if !rootSeen || len(stack) != 0 {
		return nil, fmt.Errorf("incomplete VCALENDAR structure")
	}
	return properties, nil
}

func strictPayloadParseProperties(body []byte) ([]strictPayloadProperty, error) {
	return strictPayloadParsePropertiesMode(body, false)
}

func strictPayloadParsePropertiesXML(body []byte) ([]strictPayloadProperty, error) {
	return strictPayloadParsePropertiesMode(body, true)
}

func strictPayloadNamed(properties []strictPayloadProperty, component, name string) []strictPayloadProperty {
	var selected []strictPayloadProperty
	for _, property := range properties {
		if property.component == component && property.name == name {
			selected = append(selected, property)
		}
	}
	return selected
}

func strictPayloadUnescapeText(value string) (string, error) {
	var decoded strings.Builder
	for i := 0; i < len(value); i++ {
		switch value[i] {
		case '\\':
			if i+1 >= len(value) {
				return "", fmt.Errorf("trailing backslash in TEXT value")
			}
			i++
			switch value[i] {
			case '\\':
				decoded.WriteByte('\\')
			case ';':
				decoded.WriteByte(';')
			case ',':
				decoded.WriteByte(',')
			case 'n', 'N':
				decoded.WriteByte('\n')
			case ':':
				return "", fmt.Errorf("COLON must not be escaped in TEXT value")
			default:
				return "", fmt.Errorf("invalid TEXT escape \\%c", value[i])
			}
		case ',', ';':
			return "", fmt.Errorf("unescaped delimiter %q in single TEXT value", value[i])
		case '\r', '\n':
			return "", fmt.Errorf("literal newline in TEXT value")
		default:
			decoded.WriteByte(value[i])
		}
	}
	return decoded.String(), nil
}

func strictPayloadBinary(property strictPayloadProperty) ([]byte, error) {
	if !strings.EqualFold(property.parameters["ENCODING"], "BASE64") || !strings.EqualFold(property.parameters["VALUE"], "BINARY") {
		return nil, fmt.Errorf("ATTACH is not inline BASE64 BINARY")
	}
	decoded, err := base64.StdEncoding.DecodeString(property.value)
	if err != nil {
		return nil, fmt.Errorf("invalid ATTACH base64: %w", err)
	}
	return decoded, nil
}

func strictPayloadVerifyCalendarMode(t *harness.T, label string, body []byte, fixture strictPayloadCalendarFixture, xmlNormalized bool) bool {
	properties, err := strictPayloadParsePropertiesMode(body, xmlNormalized)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return false
	}
	valid := true
	if len(properties) != 8 {
		t.Errorf("%s: semantic property count = %d, want 8", label, len(properties))
		valid = false
	}
	for _, expected := range []struct {
		component string
		name      string
		value     string
	}{
		{component: "VCALENDAR", name: "VERSION", value: "2.0"},
		{component: "VCALENDAR", name: "PRODID", value: "-//caldavtest//payload//EN"},
		{component: "VEVENT", name: "UID", value: fixture.uid},
		{component: "VEVENT", name: "DTSTAMP", value: "20260101T000000Z"},
		{component: "VEVENT", name: "DTSTART", value: "20260601T100000Z"},
		{component: "VEVENT", name: "DTEND", value: "20260601T110000Z"},
	} {
		selected := strictPayloadNamed(properties, expected.component, expected.name)
		if len(selected) != 1 || selected[0].value != expected.value {
			t.Errorf("%s: %s/%s = %+v, want exactly %q", label, expected.component, expected.name, selected, expected.value)
			valid = false
		}
	}
	summaries := strictPayloadNamed(properties, "VEVENT", "SUMMARY")
	if len(summaries) != 1 {
		t.Errorf("%s: SUMMARY count = %d, want 1", label, len(summaries))
		valid = false
	} else if summary, err := strictPayloadUnescapeText(summaries[0].value); err != nil {
		t.Errorf("%s: invalid returned SUMMARY escaping: %v", label, err)
		valid = false
	} else if summary != fixture.summary {
		t.Errorf("%s: SUMMARY semantic value changed", label)
		valid = false
	}
	attachments := strictPayloadNamed(properties, "VEVENT", "ATTACH")
	if len(attachments) != 1 {
		t.Errorf("%s: ATTACH count = %d, want 1", label, len(attachments))
		valid = false
	} else {
		if !strings.EqualFold(attachments[0].parameters["FMTTYPE"], "application/octet-stream") {
			t.Errorf("%s: ATTACH FMTTYPE changed", label)
			valid = false
		}
		binary, err := strictPayloadBinary(attachments[0])
		if err != nil {
			t.Errorf("%s: %v", label, err)
			valid = false
		} else if !bytes.Equal(binary, fixture.binary) {
			t.Errorf("%s: decoded ATTACH binary changed", label)
			valid = false
		}
	}
	return valid
}

func strictPayloadVerifyCalendar(t *harness.T, label string, body []byte, fixture strictPayloadCalendarFixture) bool {
	return strictPayloadVerifyCalendarMode(t, label, body, fixture, false)
}

func strictPayloadVerifyCalendarXML(t *harness.T, label string, body []byte, fixture strictPayloadCalendarFixture) bool {
	return strictPayloadVerifyCalendarMode(t, label, body, fixture, true)
}

func strictPayloadCalendarOutputIssues(body []byte) (int, int) {
	longLines := 0
	invalidUTF8 := 0
	for _, line := range bytes.Split(body, []byte("\r\n")) {
		if len(line) == 0 {
			continue
		}
		if len(line) > 75 {
			longLines++
		}
		if !utf8.Valid(line) {
			invalidUTF8++
		}
	}
	return longLines, invalidUTF8
}

func strictPayloadAuditCalendarOutput(t *harness.T, label string, body []byte) {
	longLines, invalidUTF8 := strictPayloadCalendarOutputIssues(body)
	if longLines != 0 {
		t.Notef("SHOULD: %s returned %d physical lines longer than 75 octets", label, longLines)
	}
	if invalidUTF8 != 0 {
		t.Notef("SHOULD: %s returned %d physical lines with split or invalid UTF-8", label, invalidUTF8)
	}
}

type strictPayloadCalendarQuery struct {
	name  string
	match string
}

func strictPayloadCalendarQueries() []strictPayloadCalendarQuery {
	return []strictPayloadCalendarQuery{
		{name: "unicode", match: "café 完成 🚀"},
		{name: "escaped-delimiters", match: "Project Σ🙂, Room; West\\Path"},
		{name: "newline", match: "West\\Path\nSecond line"},
	}
}

func strictPayloadCalendarQueryXML(value string) string {
	escaped := xmlEsc(value)
	escaped = strings.ReplaceAll(escaped, "\r", "&#13;")
	return strings.ReplaceAll(escaped, "\n", "&#10;")
}

func strictPayloadCalendarReportBody(fixture strictPayloadCalendarFixture, match string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><C:calendar-data/></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="UID"><C:text-match collation="i;octet">` + strictPayloadCalendarQueryXML(fixture.uid) + `</C:text-match></C:prop-filter><C:prop-filter name="SUMMARY"><C:text-match collation="i;octet">` + strictPayloadCalendarQueryXML(match) + `</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter></C:filter></C:calendar-query>`)
}

func strictPayloadCalendarVerifyReports(ctx context.Context, t *harness.T, calendar, path string, fixture strictPayloadCalendarFixture) error {
	for _, query := range strictPayloadCalendarQueries() {
		label := "19e.12a " + fixture.name + " " + query.name + " REPORT"
		body, err := strictExtensionReport(ctx, t, calendar, strictPayloadCalendarReportBody(fixture, query.match), path, caldavNamespace, strictExtensionCalendarDataLocal, "1", label)
		if err != nil {
			return err
		}
		strictPayloadVerifyCalendarXML(t, label+" semantic data", body, fixture)
	}
	return nil
}

func strictPayloadCalendarRoundtrip(ctx context.Context, t *harness.T, calendar string, fixture strictPayloadCalendarFixture) error {
	label := "19e.12a " + fixture.name
	path := fixtures.JoinPath(calendar, fixture.name+".ics")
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
	strictPayloadAuditCalendarOutput(t, label+" output", stored.Body)
	return strictPayloadCalendarVerifyReports(ctx, t, calendar, path, fixture)
}

func strictRunPayloadCalendar(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-payload-calendar"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-payload-calendar", "VEVENT"); err != nil {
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
		return fmt.Sprintf("strict-payload-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	}
	for _, fixture := range strictPayloadCalendarFixtures(uid) {
		if err := strictPayloadCalendarRoundtrip(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return nil
}

func registerStrictPayloadCalendar(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-payload-calendar",
		Cases: []harness.Case{
			{
				ID: "19e.12a-calendar-payload-semantics", Group: "strict-payload-calendar", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunPayloadCalendar,
			},
		},
	})
}
