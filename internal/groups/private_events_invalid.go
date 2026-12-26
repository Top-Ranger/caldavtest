package groups

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictPrivateEventsInvalidProbe struct {
	name  string
	space string
	local string
}

type strictPrivateEventsAccessOccurrence struct {
	path  string
	value string
	line  string
}

func strictPrivateEventsInvalidProbes() []strictPrivateEventsInvalidProbe {
	return []strictPrivateEventsInvalidProbe{
		{name: "duplicate-same", space: caldavNamespace, local: "valid-calendar-data"},
		{name: "duplicate-conflicting", space: caldavNamespace, local: "valid-calendar-data"},
		{name: "misplaced-event", space: caldavNamespace, local: "valid-calendar-data"},
		{name: "misplaced-alarm", space: caldavNamespace, local: "valid-calendar-data"},
		{name: "nested-extra", space: caldavNamespace, local: "valid-calendar-data"},
		{name: "outside-root", space: caldavNamespace, local: "valid-calendar-data"},
		{name: "unrecognized-token", space: calendarserverNS, local: "valid-access-restriction"},
		{name: "unrecognized-empty", space: calendarserverNS, local: "valid-access-restriction"},
		{name: "unrecognized-lowercase", space: calendarserverNS, local: "valid-access-restriction"},
	}
}

func strictPrivateEventsAccessOccurrences(body []byte) ([]strictPrivateEventsAccessOccurrence, error) {
	stack := []string{}
	occurrences := []strictPrivateEventsAccessOccurrence{}
	for _, line := range ical.Unfold(string(body)) {
		if line == "" {
			continue
		}
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "BEGIN:") {
			stack = append(stack, strings.ToUpper(strings.TrimSpace(line[len("BEGIN:"):])))
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			name := strings.ToUpper(strings.TrimSpace(line[len("END:"):]))
			if len(stack) == 0 || stack[len(stack)-1] != name {
				return nil, fmt.Errorf("mismatched END:%s", name)
			}
			stack = stack[:len(stack)-1]
			continue
		}
		name, _, value, ok := strictPrivateEventsProperty(line)
		if ok && name == "X-CALENDARSERVER-ACCESS" {
			occurrences = append(occurrences, strictPrivateEventsAccessOccurrence{path: strings.Join(stack, "/"), value: value, line: line})
		}
	}
	if len(stack) != 0 {
		return nil, fmt.Errorf("unterminated component %s", stack[len(stack)-1])
	}
	return occurrences, nil
}

func strictPrivateEventsProbeMatches(probe strictPrivateEventsInvalidProbe, occurrences []strictPrivateEventsAccessOccurrence) bool {
	matches := func(index int, path, value string) bool {
		return index < len(occurrences) && occurrences[index].path == path && occurrences[index].value == value
	}
	switch probe.name {
	case "duplicate-same":
		return len(occurrences) == 2 && matches(0, "VCALENDAR", "PUBLIC") && matches(1, "VCALENDAR", "PUBLIC")
	case "duplicate-conflicting":
		return len(occurrences) == 2 && matches(0, "VCALENDAR", "PUBLIC") && matches(1, "VCALENDAR", "PRIVATE")
	case "misplaced-event":
		return len(occurrences) == 1 && matches(0, "VCALENDAR/VEVENT", "PUBLIC")
	case "misplaced-alarm":
		return len(occurrences) == 1 && matches(0, "VCALENDAR/VEVENT/VALARM", "PRIVATE")
	case "nested-extra":
		return len(occurrences) == 2 && matches(0, "VCALENDAR", "PUBLIC") && matches(1, "VCALENDAR/VEVENT", "PRIVATE")
	case "outside-root":
		return len(occurrences) == 1 && matches(0, "", "PUBLIC")
	case "unrecognized-token":
		return len(occurrences) == 1 && matches(0, "VCALENDAR", "INVALID")
	case "unrecognized-empty":
		return len(occurrences) == 1 && matches(0, "VCALENDAR", "")
	case "unrecognized-lowercase":
		return len(occurrences) == 1 && matches(0, "VCALENDAR", "public")
	}
	return false
}

func strictPrivateEventsProbeName(body []byte) (string, error) {
	occurrences, err := strictPrivateEventsAccessOccurrences(body)
	if err != nil {
		return "", err
	}
	name := ""
	for _, probe := range strictPrivateEventsInvalidProbes() {
		if strictPrivateEventsProbeMatches(probe, occurrences) {
			if name != "" {
				return "", fmt.Errorf("ambiguous invalid access probe")
			}
			name = probe.name
		}
	}
	if name == "" {
		return "", fmt.Errorf("document does not match an invalid access probe")
	}
	return name, nil
}

func strictPrivateEventsTopLevelAccess(lines []string) int {
	stack := []string{}
	for index, line := range lines {
		upper := strings.ToUpper(line)
		if strings.HasPrefix(upper, "BEGIN:") {
			stack = append(stack, strings.ToUpper(strings.TrimSpace(line[len("BEGIN:"):])))
			continue
		}
		if strings.HasPrefix(upper, "END:") {
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
			continue
		}
		name, _, _, ok := strictPrivateEventsProperty(line)
		if ok && name == "X-CALENDARSERVER-ACCESS" && len(stack) == 1 && stack[0] == "VCALENDAR" {
			return index
		}
	}
	return -1
}

func strictPrivateEventsInsertLine(lines []string, index int, line string) []string {
	lines = append(lines, "")
	copy(lines[index+1:], lines[index:])
	lines[index] = line
	return lines
}

func strictPrivateEventsComponentLine(lines []string, want string) int {
	for index, line := range lines {
		if line == want {
			return index
		}
	}
	return -1
}

func strictPrivateEventsReplaceAccessValue(line, value string) string {
	_, left, _, ok := strictPrivateEventsProperty(line)
	if !ok {
		return line
	}
	return left + ":" + value
}

func strictPrivateEventsProbeDocument(probe strictPrivateEventsInvalidProbe, baseline []byte, uid string) ([]byte, error) {
	lines := []string{}
	for _, line := range ical.Unfold(string(baseline)) {
		if line == "" {
			continue
		}
		name, _, _, ok := strictPrivateEventsProperty(line)
		if ok && name == "UID" {
			_, left, _, _ := strictPrivateEventsProperty(line)
			line = left + ":" + uid
		}
		lines = append(lines, line)
	}
	access := strictPrivateEventsTopLevelAccess(lines)
	if access < 0 {
		return nil, fmt.Errorf("baseline has no top-level access property")
	}
	accessLine := lines[access]
	switch probe.name {
	case "duplicate-same":
		lines = strictPrivateEventsInsertLine(lines, access+1, accessLine)
	case "duplicate-conflicting":
		duplicate := strictPrivateEventsReplaceAccessValue(accessLine, "PRIVATE")
		duplicate = strings.Replace(duplicate, "X-FIXTURE=owner-roundtrip", "X-FIXTURE=duplicate", 1)
		lines = strictPrivateEventsInsertLine(lines, access+1, duplicate)
	case "misplaced-event":
		lines = append(lines[:access], lines[access+1:]...)
		index := strictPrivateEventsComponentLine(lines, "BEGIN:VEVENT")
		if index < 0 {
			return nil, fmt.Errorf("baseline has no VEVENT")
		}
		lines = strictPrivateEventsInsertLine(lines, index+1, accessLine)
	case "misplaced-alarm":
		lines = append(lines[:access], lines[access+1:]...)
		index := strictPrivateEventsComponentLine(lines, "BEGIN:VALARM")
		if index < 0 {
			return nil, fmt.Errorf("baseline has no VALARM")
		}
		lines = strictPrivateEventsInsertLine(lines, index+1, strictPrivateEventsReplaceAccessValue(accessLine, "PRIVATE"))
	case "nested-extra":
		index := strictPrivateEventsComponentLine(lines, "BEGIN:VEVENT")
		if index < 0 {
			return nil, fmt.Errorf("baseline has no VEVENT")
		}
		lines = strictPrivateEventsInsertLine(lines, index+1, "X-CALENDARSERVER-ACCESS;X-FIXTURE=nested:PRIVATE")
	case "outside-root":
		lines = append(lines[:access], lines[access+1:]...)
		lines = append(lines, accessLine)
	case "unrecognized-token":
		lines[access] = strictPrivateEventsReplaceAccessValue(accessLine, "INVALID")
	case "unrecognized-empty":
		lines[access] = strictPrivateEventsReplaceAccessValue(accessLine, "")
	case "unrecognized-lowercase":
		lines[access] = strictPrivateEventsReplaceAccessValue(accessLine, "public")
	default:
		return nil, fmt.Errorf("unknown invalid access probe %s", probe.name)
	}
	body := []byte(strings.Join(lines, "\r\n") + "\r\n")
	occurrences, err := strictPrivateEventsAccessOccurrences(body)
	if err != nil {
		return nil, err
	}
	if !strictPrivateEventsProbeMatches(probe, occurrences) {
		return nil, fmt.Errorf("constructed probe %s has the wrong access shape", probe.name)
	}
	uids := 0
	for _, line := range lines {
		name, _, value, ok := strictPrivateEventsProperty(line)
		if ok && name == "UID" {
			uids++
			if value != uid {
				return nil, fmt.Errorf("constructed probe %s changed UID to %s", probe.name, value)
			}
		}
	}
	if uids == 0 {
		return nil, fmt.Errorf("constructed probe %s has no UID", probe.name)
	}
	return body, nil
}

func strictPrivateEventsInvalidRun(ctx context.Context, t *harness.T) error {
	calendar := mkCal(ctx, t, "strict-private-events-invalid", "VEVENT")
	baselinePath := calendar + "/access-baseline.ics"
	baselineAbsolute := "/" + baselinePath
	if err := strictNotificationAbsent(ctx, t.Client, baselineAbsolute); err != nil {
		return err
	}
	baselineUID := t.Fixtures.Path("private-events-invalid-baseline") + "@caldavtest.local"
	baseline := strictPrivateEventsDocument(baselineUID, "PUBLIC")
	t.Fixtures.Track(baselinePath)
	created, err := t.Fixtures.Request(ctx, http.MethodPut, baselinePath, baseline, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("19j.2 valid baseline PUT returned HTTP %d", created.Status)
	if created.Status == http.StatusForbidden || created.Status == http.StatusMethodNotAllowed || created.Status == http.StatusConflict || created.Status == http.StatusPreconditionFailed {
		return fmt.Errorf("19j.2 baseline fixture returned HTTP %d: %w", created.Status, fixtures.ErrUnsupported)
	}
	if created.Status < 200 || created.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.2 valid baseline PUT returned HTTP %d", created.Status)
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, baselineAbsolute, baseline, "PUBLIC", "19j.2 valid baseline"); err != nil {
		return err
	}
	for _, probe := range strictPrivateEventsInvalidProbes() {
		for _, mode := range []string{"overwrite", "create"} {
			target := baselinePath
			uid := baselineUID
			if mode == "create" {
				target = calendar + "/invalid-" + probe.name + ".ics"
				uid = t.Fixtures.Path("private-events-invalid-"+probe.name) + "@caldavtest.local"
				if err := strictNotificationAbsent(ctx, t.Client, "/"+target); err != nil {
					return err
				}
				t.Fixtures.Track(target)
			}
			body, err := strictPrivateEventsProbeDocument(probe, baseline, uid)
			if err != nil {
				t.Errorf("19j.2 could not construct %s: %v", probe.name, err)
				return err
			}
			label := "19j.2 " + probe.name + " " + mode
			response, err := t.Fixtures.RequestNoRedirect(ctx, http.MethodPut, target, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
			if err != nil {
				return err
			}
			valid := strictNon2xx(t, label, response)
			if strictExpectPrecondition(t, label, response.Body, probe.space, probe.local) == nil {
				valid = false
			}
			if err := strictPrivateEventsOwnerRead(ctx, t, baselineAbsolute, baseline, "PUBLIC", label+" baseline read-back"); err != nil {
				valid = false
			}
			if mode == "create" {
				if err := strictNotificationAbsent(ctx, t.Client, "/"+target); err != nil {
					t.Errorf("%s attempted creation remains accessible: %v", label, err)
					valid = false
				}
			}
			if !valid {
				return fmt.Errorf("%s rejection or state preservation failed", label)
			}
		}
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, baselineAbsolute, baseline, "PUBLIC", "19j.2 final baseline"); err != nil {
		return err
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, "/"+calendar)
	if err != nil {
		return err
	}
	if len(members) != 1 || !members[baselineAbsolute] {
		t.Errorf("19j.2 final membership = %v, want only %s", members, baselineAbsolute)
		return fmt.Errorf("19j.2 final membership differs")
	}
	t.Notef("19j.2 completed nine invalid profiles in overwrite and create modes with exact preconditions, recorded statuses, preserved baseline data, and attempted-create absence")
	return nil
}

func strictPrivateEventsInvalidCase() harness.Case {
	return harness.Case{
		ID: "19j.2-invalid-access-properties", Group: "private-events", Kind: harness.Negative,
		Requires: []string{"calendar-access", "calendarserver-private-events"}, RequiresFunc: strictPrivateEventsRequired,
		SkipDetail: "calendar access or calendarserver-private-events not advertised",
		Run:        strictPrivateEventsInvalidRun,
	}
}
