package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

type strictLimitDateProperty struct {
	name  string
	value time.Time
}

func strictLimitProbeDateProperties(body []byte) []strictLimitDateProperty {
	var properties []strictLimitDateProperty
	for _, line := range ical.Unfold(string(body)) {
		parts := strictICalSplitUnquoted(line, ':')
		if len(parts) < 2 {
			continue
		}
		name := strings.ToUpper(strictICalSplitUnquoted(parts[0], ';')[0])
		switch name {
		case "DTSTAMP", "DTSTART", "DTEND", "DUE", "RECURRENCE-ID", "CREATED", "LAST-MODIFIED", "COMPLETED":
		default:
			continue
		}
		value := strings.Join(parts[1:], ":")
		parsed, err := time.Parse(strictLimitDateLayout, value)
		if err != nil {
			parsed, err = time.Parse("20060102", value)
		}
		if err == nil {
			properties = append(properties, strictLimitDateProperty{name: name, value: parsed})
		}
	}
	return properties
}

func strictLimitProbeInstanceCount(body []byte) int {
	count := 1
	for _, property := range strictICalProperties(body, "RRULE") {
		for _, part := range strings.Split(property.Value, ";") {
			name, value, found := strings.Cut(part, "=")
			if found && strings.EqualFold(name, "COUNT") {
				if parsed, err := strconv.Atoi(value); err == nil {
					count = parsed
				}
			}
		}
	}
	return count
}

func strictLimitProbeAttendeeCount(body []byte) int {
	counts := map[int]int{}
	maximum := 0
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		counts[property.Instance]++
		if counts[property.Instance] > maximum {
			maximum = counts[property.Instance]
		}
	}
	return maximum
}

func strictLimitProbeViolations(state *strictCalendarLimitState, body []byte) map[string]bool {
	violations := map[string]bool{}
	if limit := state.Numbers["max-resource-size"]; limit > 0 && len(body) > limit {
		violations["max-resource-size"] = true
	}
	if limit := state.Numbers["max-instances"]; limit > 0 && strictLimitProbeInstanceCount(body) > limit {
		violations["max-instances"] = true
	}
	if limit := state.Numbers["max-attendees-per-instance"]; limit > 0 && strictLimitProbeAttendeeCount(body) > limit {
		violations["max-attendees-per-instance"] = true
	}
	unoverriddenRecurrence := len(strictICalProperties(body, "RRULE")) != 0 && len(strictICalProperties(body, "RECURRENCE-ID")) == 0
	for _, property := range strictLimitProbeDateProperties(body) {
		if unoverriddenRecurrence {
			switch property.name {
			case "DTSTART", "DTEND", "DUE", "RECURRENCE-ID":
				continue
			}
		}
		if min, present := state.Dates["min-date-time"]; present && property.value.Before(min) {
			violations["min-date-time"] = true
		}
		if max, present := state.Dates["max-date-time"]; present && property.value.After(max) {
			violations["max-date-time"] = true
		}
	}
	return violations
}

func strictLimitProbeAllowed(t *harness.T, state *strictCalendarLimitState, target, label string, body []byte) bool {
	violations := strictLimitProbeViolations(state, body)
	if !violations[target] {
		t.Errorf("%s: fixture does not violate %s", label, target)
		return false
	}
	for _, name := range strictLimitPropertyNames {
		if name != target && violations[name] {
			t.Notef("%s skipped because the fixture also violates %s", label, name)
			return false
		}
	}
	return true
}

func strictLimitOverrideDocument(uid string, dtstamp, masterStart, recurrenceID, overrideStart time.Time) []byte {
	return []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:" + strictLimitFormatDate(dtstamp) + "\r\nDTSTART:" + strictLimitFormatDate(masterStart) + "\r\nRRULE:FREQ=SECONDLY;COUNT=2\r\nSUMMARY:Limit master\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nRECURRENCE-ID:" + strictLimitFormatDate(recurrenceID) + "\r\nDTSTAMP:" + strictLimitFormatDate(dtstamp) + "\r\nDTSTART:" + strictLimitFormatDate(overrideStart) + "\r\nSUMMARY:Limit override\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

func strictLimitOverBody(t *harness.T, state *strictCalendarLimitState, target, variant, uid string) ([]byte, bool) {
	switch target {
	case "max-resource-size":
		base, ok := strictLimitSafeDocument(state, uid, 0)
		if !ok {
			t.Notef("%s fixture skipped because min-date-time equals max-date-time", target)
			return nil, false
		}
		body, err := strictLimitPadDocument(base, state.Numbers[target]+1)
		if err != nil {
			t.Notef("%s over-limit fixture skipped: %v", target, err)
			return nil, false
		}
		return body, true
	case "min-date-time":
		min := state.Dates[target]
		if strictLimitHasConflictOnlyRange(state) {
			t.Notef("%s fixtures skipped because min-date-time equals max-date-time", target)
			return nil, false
		}
		if min.Add(-time.Second).Year() < 1 {
			t.Notef("%s fixtures skipped because the prior second is outside the iCalendar range", target)
			return nil, false
		}
		if variant == "overridden" {
			recurrenceID := min.Add(time.Second)
			if max, present := state.Dates["max-date-time"]; present && !max.After(recurrenceID) {
				t.Notef("overridden min-date-time fixture skipped because its recurrence ID would equal or exceed max-date-time")
				return nil, false
			}
			if limit := state.Numbers["max-instances"]; limit > 0 && limit < 2 {
				t.Notef("overridden min-date-time fixture skipped because max-instances=%d", limit)
				return nil, false
			}
			return strictLimitOverrideDocument(uid, min, min, recurrenceID, min.Add(-time.Second)), true
		}
		return strictLimitDocument(uid, min, min.Add(-time.Second), nil, "", 0), true
	case "max-date-time":
		max := state.Dates[target]
		if max.Add(time.Second).Year() > 9999 {
			t.Notef("%s fixtures skipped because the next second is outside the iCalendar range", target)
			return nil, false
		}
		dtstamp := max.Add(-time.Second)
		if min, present := state.Dates["min-date-time"]; present && dtstamp.Before(min) {
			t.Notef("%s fixtures skipped because no non-boundary DTSTAMP fits the advertised range", target)
			return nil, false
		}
		if variant == "overridden" {
			masterStart := max.Add(-2 * time.Second)
			recurrenceID := max.Add(-time.Second)
			if min, present := state.Dates["min-date-time"]; present && masterStart.Before(min) {
				t.Notef("overridden max-date-time fixture skipped because its master would precede min-date-time")
				return nil, false
			}
			if limit := state.Numbers["max-instances"]; limit > 0 && limit < 2 {
				t.Notef("overridden max-date-time fixture skipped because max-instances=%d", limit)
				return nil, false
			}
			return strictLimitOverrideDocument(uid, masterStart, masterStart, recurrenceID, max.Add(time.Second)), true
		}
		return strictLimitDocument(uid, dtstamp, max.Add(time.Second), nil, "", 0), true
	case "max-instances":
		if strictLimitHasConflictOnlyRange(state) {
			t.Notef("%s fixture skipped because min-date-time equals max-date-time", target)
			return nil, false
		}
		count := state.Numbers[target] + 1
		start := strictLimitSafeStart(state)
		if _, present := state.Dates["min-date-time"]; !present {
			if max, exists := state.Dates["max-date-time"]; exists {
				start = max.Add(-time.Duration(count) * time.Second)
			}
		}
		if start.Year() < 1 || start.Year() > 9999 {
			t.Notef("%s fixture skipped because the fixture start is outside the iCalendar range", target)
			return nil, false
		}
		return strictLimitDocument(uid, start, start, nil, fmt.Sprintf("FREQ=SECONDLY;COUNT=%d", count), 0), true
	case "max-attendees-per-instance":
		body, ok := strictLimitSafeDocument(state, uid, state.Numbers[target]+1)
		if !ok {
			t.Notef("%s fixture skipped because min-date-time equals max-date-time", target)
			return nil, false
		}
		return body, true
	}
	return nil, false
}

func strictLimitUID(t *harness.T, target, variant, operation string) string {
	return fmt.Sprintf("strict-limit-rejection-%s-%s-%s-%x@caldavtest.local", target, variant, operation, t.Fixtures.RNG().Uint64())
}

func strictLimitSnapshot(ctx context.Context, t *harness.T) (map[string][]byte, error) {
	return strictDefaultCalendarObjectState(ctx, t)
}

func strictLimitExpectRollback(ctx context.Context, t *harness.T, label string, before map[string][]byte) error {
	after, err := strictLimitSnapshot(ctx, t)
	if err != nil {
		return err
	}
	strictExpectCalendarObjectState(t, label, before, after)
	return nil
}

func strictLimitRunPutVariant(ctx context.Context, t *harness.T, state *strictCalendarLimitState, target, variant string) (bool, error) {
	createUID := strictLimitUID(t, target, variant, "create")
	createBody, ok := strictLimitOverBody(t, state, target, variant, createUID)
	if !ok || !strictLimitProbeAllowed(t, state, target, target+" "+variant+" PUT create", createBody) {
		return false, nil
	}
	createPath := fixtures.JoinPath(state.Calendar, target+"-"+variant+"-create.ics")
	t.Fixtures.Track(createPath)
	before, err := strictLimitSnapshot(ctx, t)
	if err != nil {
		return false, err
	}
	resp, err := t.Fixtures.Request(ctx, "PUT", createPath, createBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return false, err
	}
	label := target + " " + variant + " PUT create"
	strictExpectErrorIn(t, label, resp, caldavNamespace, target, 403, 409)
	if err := strictLimitExpectRollback(ctx, t, label, before); err != nil {
		return true, err
	}
	created, err := t.Fixtures.GET(ctx, createPath)
	if err != nil {
		return true, err
	}
	if created.Status != 404 {
		t.Errorf("%s: target GET returned HTTP %d, want 404", label, created.Status)
	}

	overwriteUID := strictLimitUID(t, target, variant, "overwrite")
	overwriteBody, ok := strictLimitOverBody(t, state, target, variant, overwriteUID)
	if !ok || !strictLimitProbeAllowed(t, state, target, target+" "+variant+" PUT overwrite", overwriteBody) {
		return true, nil
	}
	baselineBody, ok := strictLimitSafeDocument(state, overwriteUID, 0)
	if !ok {
		return true, nil
	}
	if violations := strictLimitProbeViolations(state, baselineBody); len(violations) != 0 {
		t.Notef("%s overwrite skipped because its valid baseline violates %v", target+" "+variant, violations)
		return true, nil
	}
	overwritePath := fixtures.JoinPath(state.Calendar, target+"-"+variant+"-overwrite.ics")
	t.Fixtures.Track(overwritePath)
	resp, err = t.Fixtures.Request(ctx, "PUT", overwritePath, baselineBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return true, err
	}
	if !strictExpectStatus(t, target+" "+variant+" valid baseline", resp, 201) {
		return true, fmt.Errorf("valid baseline returned HTTP %d", resp.Status)
	}
	baseline, err := t.Fixtures.GET(ctx, overwritePath)
	if err != nil {
		return true, err
	}
	if !strictExpectStatus(t, target+" "+variant+" baseline GET", baseline, 200) {
		return true, fmt.Errorf("baseline GET returned HTTP %d", baseline.Status)
	}
	before, err = strictLimitSnapshot(ctx, t)
	if err != nil {
		return true, err
	}
	resp, err = t.Fixtures.Request(ctx, "PUT", overwritePath, overwriteBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return true, err
	}
	label = target + " " + variant + " PUT overwrite"
	strictExpectErrorIn(t, label, resp, caldavNamespace, target, 403, 409)
	if err := strictLimitExpectRollback(ctx, t, label, before); err != nil {
		return true, err
	}
	stored, err := t.Fixtures.GET(ctx, overwritePath)
	if err != nil {
		return true, err
	}
	if stored.Status != 200 {
		t.Errorf("%s: source GET returned HTTP %d, want 200", label, stored.Status)
	} else if !ical.EqualUnordered(baseline.Body, stored.Body) {
		t.Errorf("%s: source changed semantically", label)
	}
	return true, nil
}

func strictLimitRunTransfer(ctx context.Context, t *harness.T, destination, source *strictCalendarLimitState, target, method string) (bool, error) {
	variant := "transfer-" + strings.ToLower(method)
	uid := strictLimitUID(t, target, variant, strings.ToLower(method))
	body, ok := strictLimitOverBody(t, destination, target, "explicit", uid)
	if !ok || !strictLimitProbeAllowed(t, destination, target, target+" "+method+" destination", body) {
		return false, nil
	}
	if violations := strictLimitProbeViolations(source, body); len(violations) != 0 {
		t.Notef("%s %s skipped because the source calendar violations are %v", target, method, violations)
		return false, nil
	}
	sourcePath := fixtures.JoinPath(source.Calendar, target+"-"+strings.ToLower(method)+"-source.ics")
	t.Fixtures.Track(sourcePath)
	resp, err := t.Fixtures.Request(ctx, "PUT", sourcePath, body, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return false, err
	}
	if resp.Status != 201 {
		strictNoteStatus(t, target+" "+method+" incompatible source control", resp)
		t.Notef("%s %s skipped because the source calendar rejected the over-limit fixture with HTTP %d", target, method, resp.Status)
		return false, nil
	}
	baseline, err := t.Fixtures.GET(ctx, sourcePath)
	if err != nil {
		return false, err
	}
	if !strictExpectStatus(t, target+" "+method+" source GET", baseline, 200) {
		return false, fmt.Errorf("source GET returned HTTP %d", baseline.Status)
	}
	violations := strictLimitProbeViolations(destination, baseline.Body)
	if !violations[target] {
		t.Notef("%s %s skipped because source normalization removed the %s violation", target, method, target)
		return false, nil
	}
	for _, name := range strictLimitPropertyNames {
		if name != target && violations[name] {
			t.Notef("%s %s skipped because stored source data also violates %s", target, method, name)
			return false, nil
		}
	}
	destinationPath := fixtures.JoinPath(destination.Calendar, target+"-"+strings.ToLower(method)+"-destination.ics")
	t.Fixtures.Track(destinationPath)
	before, err := strictLimitSnapshot(ctx, t)
	if err != nil {
		return false, err
	}
	resp, err = t.Fixtures.Request(ctx, method, sourcePath, nil, map[string]string{
		"Destination": t.Client.Root() + "/" + destinationPath,
		"Overwrite":   "F",
	})
	if err != nil {
		return false, err
	}
	label := target + " " + method + " over-limit destination"
	strictExpectErrorIn(t, label, resp, caldavNamespace, target, 403, 409)
	if err := strictLimitExpectRollback(ctx, t, label, before); err != nil {
		return true, err
	}
	storedSource, err := t.Fixtures.GET(ctx, sourcePath)
	if err != nil {
		return true, err
	}
	if storedSource.Status != 200 {
		t.Errorf("%s: source GET returned HTTP %d, want 200", label, storedSource.Status)
	} else if !ical.EqualUnordered(baseline.Body, storedSource.Body) {
		t.Errorf("%s: source changed semantically", label)
	}
	storedDestination, err := t.Fixtures.GET(ctx, destinationPath)
	if err != nil {
		return true, err
	}
	if storedDestination.Status != 404 {
		t.Errorf("%s: destination GET returned HTTP %d, want 404", label, storedDestination.Status)
	}
	return true, nil
}

func strictLimitRunTarget(ctx context.Context, t *harness.T, destination *strictCalendarLimitState, target string) (int, error) {
	if _, present := destination.Values[target]; !present {
		t.Notef("%s rejection variants skipped because the destination does not advertise the limit", target)
		return 0, nil
	}
	switch target {
	case "max-resource-size":
		if _, ok := strictLimitNumberVariant(t, destination, target, strictLimitSizeFixtureCap); !ok {
			return 0, nil
		}
	case "max-instances":
		if _, ok := strictLimitNumberVariant(t, destination, target, strictLimitInstanceFixtureCap); !ok {
			return 0, nil
		}
	case "max-attendees-per-instance":
		if _, ok := strictLimitNumberVariant(t, destination, target, strictLimitAttendeeFixtureCap); !ok {
			return 0, nil
		}
	}
	attempted := 0
	variants := []string{"explicit"}
	if target == "min-date-time" || target == "max-date-time" {
		variants = append(variants, "overridden")
	}
	for _, variant := range variants {
		ran, err := strictLimitRunPutVariant(ctx, t, destination, target, variant)
		if err != nil {
			return attempted, err
		}
		if ran {
			attempted++
		}
	}
	sourceCalendar, err := strictCreateDefaultCalendarFixture(ctx, t, "limit-rejection-source-"+target)
	if err != nil {
		return attempted, err
	}
	source, err := strictReadOptionalCalendarLimits(ctx, t, sourceCalendar)
	if err != nil {
		return attempted, err
	}
	for _, method := range []string{"COPY", "MOVE"} {
		ran, err := strictLimitRunTransfer(ctx, t, destination, source, target, method)
		if err != nil {
			return attempted, err
		}
		if ran {
			attempted++
		}
	}
	return attempted, nil
}

func registerStrictLimitRejection(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-limit-rejection",
		Cases: []harness.Case{
			{
				ID: "19d.28a-collection-limit-rejection", Group: "strict-limit-rejection", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					calendar, err := strictCreateDefaultCalendarFixture(ctx, t, "limit-rejection-destination")
					if err != nil {
						return err
					}
					destination, err := strictReadOptionalCalendarLimits(ctx, t, calendar)
					if err != nil {
						return err
					}
					if len(destination.Values) == 0 {
						return fmt.Errorf("destination calendar does not advertise any collection limits: %w", fixtures.ErrUnsupported)
					}
					attempted := 0
					for _, target := range strictLimitPropertyNames {
						ran, err := strictLimitRunTarget(ctx, t, destination, target)
						if err != nil {
							return err
						}
						attempted += ran
					}
					if attempted == 0 {
						return fmt.Errorf("no safe isolated over-limit fixtures could be constructed: %w", fixtures.ErrUnsupported)
					}
					return nil
				},
			},
		},
	})
}
