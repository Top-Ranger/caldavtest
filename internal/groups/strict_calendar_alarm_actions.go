package groups

import (
	"context"
	"encoding/base64"
	"fmt"
	"sort"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictAlarmActionSound = "//////////8="

type strictAlarmActionFixture struct {
	name   string
	body   []byte
	action string
	note   string
}

func strictAlarmActionSpec(action string) strictAlarmSpec {
	spec := strictAlarmParentSpec("VEVENT", "DISPLAY")
	alarm := strictAlarmNode("DISPLAY")
	alarm.properties[0] = "ACTION:" + action
	spec.alarms = append(spec.alarms, alarm)
	return spec
}

func strictAlarmActionNewFixture(name, action, note string, spec strictAlarmSpec, uid func(string) string) strictAlarmActionFixture {
	return strictAlarmActionFixture{name: name, body: strictRequiredSerialize(strictAlarmBuild(uid(name), spec)), action: action, note: note}
}

func strictAlarmActionFixtures(uid func(string) string) []strictAlarmActionFixture {
	audio := strictAlarmParentSpec("VEVENT", "AUDIO")
	audio.alarms[0].properties[2] = "ATTACH;FMTTYPE=audio/basic;ENCODING=BASE64;VALUE=BINARY:" + strictAlarmActionSound
	return []strictAlarmActionFixture{
		strictAlarmActionNewFixture("known-display", "DISPLAY", "", strictAlarmParentSpec("VEVENT", "DISPLAY"), uid),
		strictAlarmActionNewFixture("sound-audio", "AUDIO", "inline sound attachment accepted; decoded binary preserved", audio, uid),
		strictAlarmActionNewFixture("unknown-x-name", "X-CALDAVTEST-UNKNOWN", "unknown x-name action preserved; execution and ignoring are user-agent behavior not observable through CalDAV", strictAlarmActionSpec("X-CALDAVTEST-UNKNOWN"), uid),
		strictAlarmActionNewFixture("unknown-iana-token", "CALDAVTEST-UNKNOWN", "unknown iana-token action preserved; execution and ignoring are user-agent behavior not observable through CalDAV", strictAlarmActionSpec("CALDAVTEST-UNKNOWN"), uid),
	}
}

func strictAlarmActionCanonicalBinary(body []byte) ([]byte, error) {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		nameAndParameters := strictICalSplitUnquoted(parts[0], ';')
		if !strings.EqualFold(strings.TrimSpace(nameAndParameters[0]), "ATTACH") {
			continue
		}
		parameters := map[string]string{}
		ordered := make([]string, 0, len(nameAndParameters)-1)
		for _, parameter := range nameAndParameters[1:] {
			ordered = append(ordered, strings.TrimSpace(parameter))
			name, value, found := strings.Cut(parameter, "=")
			if found {
				parameters[strings.ToUpper(strings.TrimSpace(name))] = strings.Trim(strings.TrimSpace(value), `"`)
			}
		}
		sort.Strings(ordered)
		prefix := nameAndParameters[0]
		if len(ordered) != 0 {
			prefix += ";" + strings.Join(ordered, ";")
		}
		value := strings.Join(parts[1:], ":")
		if strings.EqualFold(parameters["ENCODING"], "BASE64") && strings.EqualFold(parameters["VALUE"], "BINARY") {
			decoded, err := base64.StdEncoding.DecodeString(value)
			if err != nil {
				return nil, err
			}
			value = base64.StdEncoding.EncodeToString(decoded)
		}
		lines[i] = prefix + ":" + value
	}
	return []byte(strings.Join(lines, "\r\n")), nil
}

func strictAlarmActionEqual(expected, actual []byte) (bool, error) {
	canonicalExpected, err := strictAlarmActionCanonicalBinary(expected)
	if err != nil {
		return false, fmt.Errorf("expected inline binary: %w", err)
	}
	canonicalActual, err := strictAlarmActionCanonicalBinary(actual)
	if err != nil {
		return false, fmt.Errorf("stored inline binary: %w", err)
	}
	return ical.EqualUnordered(canonicalExpected, canonicalActual), nil
}

func strictAlarmActionCount(body []byte, action string) int {
	count := 0
	depth := 0
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		upper := strings.ToUpper(trimmed)
		if strings.HasPrefix(upper, "BEGIN:") {
			if strings.EqualFold(strings.TrimSpace(trimmed[len("BEGIN:"):]), "VALARM") {
				depth++
			}
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if strings.EqualFold(strings.TrimSpace(trimmed[len("END:"):]), "VALARM") && depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 {
			continue
		}
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		name := strings.ToUpper(strings.TrimSpace(strictICalSplitUnquoted(parts[0], ';')[0]))
		if name == "ACTION" && strings.TrimSpace(strings.Join(parts[1:], ":")) == action {
			count++
		}
	}
	return count
}

func strictAlarmActionCheckStored(ctx context.Context, t *harness.T, label, path string, fixture strictAlarmActionFixture) error {
	stored, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" GET", stored, 200) {
		return fmt.Errorf("%s GET returned HTTP %d", label, stored.Status)
	}
	equal, err := strictAlarmActionEqual(fixture.body, stored.Body)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return nil
	}
	if !equal {
		t.Errorf("%s: stored object changed semantically", label)
		return nil
	}
	if fixture.action != "" && strictAlarmActionCount(stored.Body, fixture.action) != 1 {
		t.Errorf("%s: stored object does not preserve exactly one ACTION:%s", label, fixture.action)
		return nil
	}
	if fixture.note != "" {
		t.Notef("%s: %s", label, fixture.note)
	}
	return nil
}

func strictAlarmActionRoundtrip(ctx context.Context, t *harness.T, calendar string, fixture strictAlarmActionFixture) error {
	label := "19e.11a " + fixture.name
	path := fixtures.JoinPath(calendar, fixture.name+".ics")
	resp, err := strictPutCalendarData(ctx, t, path, fixture.body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, label+" PUT", resp, 200, 201, 204) {
		return fmt.Errorf("%s PUT returned HTTP %d", label, resp.Status)
	}
	return strictAlarmActionCheckStored(ctx, t, label, path, fixture)
}

func strictAlarmActionProcedure(ctx context.Context, t *harness.T, calendar string, uid func(string) string) error {
	fixture := strictAlarmActionNewFixture("procedure", "PROCEDURE", "PROCEDURE accepted; Appendix A deprecation and actionvalue iana-token tension recorded", strictAlarmActionSpec("PROCEDURE"), uid)
	label := "19e.11a procedure"
	path := fixtures.JoinPath(calendar, fixture.name+".ics")
	resp, err := strictPutCalendarData(ctx, t, path, fixture.body, "text/calendar; charset=utf-8")
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PUT", resp)
	switch resp.Status {
	case 200, 201, 204:
		return strictAlarmActionCheckStored(ctx, t, label, path, fixture)
	case 403, 409:
		if strictExpectPrecondition(t, label+" rejection", resp.Body, caldavNamespace, "valid-calendar-data") != nil {
			t.Notef("%s: PROCEDURE rejected; Appendix A deprecation and actionvalue iana-token tension recorded", label)
		}
		stored, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if !strictExpectStatus(t, label+" rejected GET", stored, 404) {
			return fmt.Errorf("%s rejected GET returned HTTP %d", label, stored.Status)
		}
		return nil
	default:
		t.Errorf("%s: PUT returned HTTP %d, want 200/201/204 or 403/409", label, resp.Status)
		return fmt.Errorf("%s returned HTTP %d", label, resp.Status)
	}
}

func strictRunAlarmActions(ctx context.Context, t *harness.T) error {
	calendar := strings.TrimPrefix(t.Fixtures.HomePath(t.Feats.CalendarHome, "strict-calendar-alarm-actions"), "/")
	if err := t.Fixtures.MKCALENDAR(ctx, calendar, "strict-calendar-alarm-actions", "VEVENT"); err != nil {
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
		return fmt.Sprintf("strict-alarm-action-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	}
	for _, fixture := range strictAlarmActionFixtures(uid) {
		if err := strictAlarmActionRoundtrip(ctx, t, calendar, fixture); err != nil {
			return err
		}
	}
	return strictAlarmActionProcedure(ctx, t, calendar, uid)
}

func registerStrictAlarmActions(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-calendar-alarm-actions",
		Cases: []harness.Case{
			{
				ID: "19e.11a-calendar-alarm-actions", Group: "strict-calendar-alarm-actions", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: strictRunAlarmActions,
			},
		},
	})
}
