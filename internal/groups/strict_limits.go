package groups

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const strictAttendeeLimitFixtureCap = 32

type strictAttendeeLimitFixture struct {
	CalendarPath  string
	Organizer     string
	Attendee      string
	Limit         int
	DeliveryState map[string][]byte
}

func strictReadCalendarPropertyWithClient(ctx context.Context, cl *client.Client, path, space, local string) (string, bool, error) {
	path = strictReportPath(path)
	resp, err := cl.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    strings.TrimPrefix(path, "/"),
		Body:    dav.PropfindBody(false, `<C:`+local+` xmlns:C="`+space+`"/>`),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", false, err
	}
	if resp.Status != 207 {
		return "", false, fmt.Errorf("PROPFIND %s returned HTTP %d", path, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", false, err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return "", false, fmt.Errorf("PROPFIND %s omitted the target response", path)
	}
	if property := strictXMLProperty(response, space, local, 200); property != nil {
		return strictXMLText(property), true, nil
	}
	if strictXMLProperty(response, space, local, 404) != nil {
		return "", false, nil
	}
	return "", false, fmt.Errorf("PROPFIND %s lacks a propstat for {%s}%s", path, space, local)
}

func strictReadAttendeeLimit(ctx context.Context, t *harness.T, path string) (int, error) {
	if t.Client2 == nil {
		return 0, fmt.Errorf("second user is required: %w", fixtures.ErrUnsupported)
	}
	value, present, err := strictReadCalendarPropertyWithClient(ctx, t.Client2, path, caldavNamespace, "max-attendees-per-instance")
	if err != nil {
		return 0, err
	}
	if !present {
		return 0, fmt.Errorf("calendar does not define max-attendees-per-instance: %w", fixtures.ErrUnsupported)
	}
	limit, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || limit <= 0 {
		return 0, fmt.Errorf("max-attendees-per-instance value %q is not a positive integer", value)
	}
	if limit > strictAttendeeLimitFixtureCap {
		return 0, fmt.Errorf("advertised attendee limit %d exceeds the safe fixture cap %d: %w", limit, strictAttendeeLimitFixtureCap, fixtures.ErrUnsupported)
	}
	return limit, nil
}

func strictCreateAttendeeLimitFixture(ctx context.Context, t *harness.T, suffix string) (*strictAttendeeLimitFixture, error) {
	calendarPath, organizer, err := strictCreateSecondUserSchedulingCalendar(ctx, t, suffix)
	if err != nil {
		return nil, err
	}
	complete := false
	defer func() {
		if !complete {
			strictCleanupSecondUserSchedulingCalendar(ctx, t, calendarPath)
		}
	}()
	limit, err := strictReadAttendeeLimit(ctx, t, calendarPath)
	if err != nil {
		return nil, err
	}
	before, err := strictDefaultCalendarObjectState(ctx, t)
	if err != nil {
		return nil, err
	}
	complete = true
	return &strictAttendeeLimitFixture{
		CalendarPath:  calendarPath,
		Organizer:     organizer,
		Attendee:      t.Feats.CalendarUserAddresses[0],
		Limit:         limit,
		DeliveryState: before,
	}, nil
}

func strictAttendeeLines(attendee string, count int) string {
	lines := make([]string, 0, count)
	for i := 0; i < count; i++ {
		value := fmt.Sprintf("mailto:attendee-%d@example.test", i)
		agent := "NONE"
		if i == 0 {
			value = attendee
			agent = "SERVER"
		}
		lines = append(lines, strictSchedulingAgentProperty("ATTENDEE", value, agent))
	}
	return strings.Join(lines, "\r\n")
}

func strictAttendeeLimitBody(uid, organizer, attendee string, masterCount, overrideCount int) []byte {
	organizerLine := strictSchedulingAgentProperty("ORGANIZER", organizer, "SERVER")
	return strictSchedulingRecurrenceBody(
		uid,
		organizerLine,
		organizerLine,
		strictAttendeeLines(attendee, masterCount),
		strictAttendeeLines(attendee, overrideCount),
	)
}

func strictExpectAttendeeInstanceCounts(t *harness.T, label string, body []byte, instances, want int) {
	counts := map[int]int{}
	for _, attendee := range strictICalProperties(body, "ATTENDEE") {
		counts[attendee.Instance]++
	}
	if len(counts) != instances {
		t.Errorf("%s: found %d component instances with attendees, want %d", label, len(counts), instances)
	}
	for instance, count := range counts {
		if count != want {
			t.Errorf("%s: component instance %d has %d attendees, want %d", label, instance, count, want)
		}
	}
}

func strictExpectProtectedAttendeeLimit(ctx context.Context, t *harness.T, path string, limit int) error {
	property := `<C:max-attendees-per-instance xmlns:C="urn:ietf:params:xml:ns:caldav">` + strconv.Itoa(limit+1) + `</C:max-attendees-per-instance>`
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "PROPPATCH",
		Path:   strings.TrimPrefix(strictReportPath(path), "/"),
		Body:   dav.PropPatchSetBody(property),
	})
	if err != nil {
		return err
	}
	label := "protected max-attendees-per-instance PROPPATCH"
	response := strictProtectedPropupdateResponse(t, label, path, resp)
	if response != nil {
		strictExpectFailedPropstat(t, label, response, caldavNamespace, "max-attendees-per-instance", 403)
		strictExpectNo200Propstats(t, label, response)
	}
	if len(resp.Body) > 0 {
		strictNoteXMLElement(t, label, resp.Body, davNamespace, "cannot-modify-protected-property")
	}
	value, present, err := strictReadCalendarPropertyWithClient(ctx, t.Client2, path, caldavNamespace, "max-attendees-per-instance")
	if err != nil {
		return err
	}
	if !present || strings.TrimSpace(value) != strconv.Itoa(limit) {
		t.Errorf("%s changed the value to %q, present=%v; want %d", label, value, present, limit)
	}
	return nil
}

func strictAttendeeLimitAllpropNote(ctx context.Context, t *harness.T, path string) error {
	path = strictReportPath(path)
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    strings.TrimPrefix(path, "/"),
		Body:    dav.PropfindBody(true),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return err
	}
	if resp.Status != 207 {
		return fmt.Errorf("allprop PROPFIND %s returned HTTP %d", path, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return err
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		return fmt.Errorf("allprop PROPFIND %s omitted the target response", path)
	}
	if strictXMLProperty(response, caldavNamespace, "max-attendees-per-instance", 200) != nil {
		t.Notef("SHOULD NOT: max-attendees-per-instance was returned by DAV:allprop")
	}
	return nil
}

func strictRunAttendeeLimitExceeded(ctx context.Context, t *harness.T) error {
	fixture, err := strictCreateAttendeeLimitFixture(ctx, t, "attendee-exceeded")
	if err != nil {
		return err
	}
	defer strictCleanupSecondUserSchedulingCalendar(ctx, t, fixture.CalendarPath)
	baselineUID := fmt.Sprintf("strict-attendee-baseline-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	baselineBody := strictAttendeeLimitBody(baselineUID, fixture.Organizer, fixture.Attendee, fixture.Limit, fixture.Limit)
	baselinePath := fixtures.JoinPath(fixture.CalendarPath, "baseline.ics")
	resp, err := strictPutSecondUserSchedulingObject(ctx, t, baselinePath, baselineBody)
	if err != nil {
		return err
	}
	if resp.Status != 201 {
		return fmt.Errorf("valid exact-limit baseline PUT returned HTTP %d, want 201", resp.Status)
	}
	baseline, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: baselinePath})
	if err != nil {
		return err
	}
	if baseline.Status != 200 {
		return fmt.Errorf("valid exact-limit baseline GET returned HTTP %d", baseline.Status)
	}
	strictExpectAttendeeInstanceCounts(t, "valid exact-limit baseline", baseline.Body, 2, fixture.Limit)
	before, err := strictDefaultCalendarObjectState(ctx, t)
	if err != nil {
		return err
	}
	added := strictTrackCalendarChanges(t, fixture.DeliveryState, before)
	if len(added) != 1 {
		t.Errorf("valid exact-limit baseline created %d attendee objects, want 1", len(added))
	}
	createUID := fmt.Sprintf("strict-attendee-exceeded-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
	for _, probe := range []struct {
		name   string
		path   string
		uid    string
		create bool
	}{
		{name: "create", path: fixtures.JoinPath(fixture.CalendarPath, "exceeded.ics"), uid: createUID, create: true},
		{name: "overwrite", path: baselinePath, uid: baselineUID},
	} {
		body := strictAttendeeLimitBody(probe.uid, fixture.Organizer, fixture.Attendee, fixture.Limit, fixture.Limit+1)
		resp, err := strictPutSecondUserSchedulingObject(ctx, t, probe.path, body)
		if err != nil {
			return err
		}
		label := "above-limit attendee " + probe.name
		strictExpectErrorIn(t, label, resp, caldavNamespace, "max-attendees-per-instance", 403, 409)
		after, err := strictDefaultCalendarObjectState(ctx, t)
		if err != nil {
			return err
		}
		strictExpectCalendarObjectState(t, label, before, after)
		stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: probe.path})
		if err != nil {
			return err
		}
		if probe.create {
			if stored.Status != 404 {
				t.Errorf("%s: target GET returned HTTP %d, want 404", label, stored.Status)
			}
			continue
		}
		if stored.Status != 200 {
			t.Errorf("%s: source GET returned HTTP %d, want 200", label, stored.Status)
			continue
		}
		if !ical.EqualUnordered(baseline.Body, stored.Body) {
			t.Errorf("%s: source calendar object changed semantically", label)
		}
		strictExpectAttendeeInstanceCounts(t, label+" preserved source", stored.Body, 2, fixture.Limit)
	}
	return nil
}

func registerStrictLimits(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-limits",
		Cases: []harness.Case{
			{
				ID: "19d.5-max-attendees-boundary", Group: "strict-limits", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					fixture, err := strictCreateAttendeeLimitFixture(ctx, t, "attendee-boundary")
					if err != nil {
						return err
					}
					defer strictCleanupSecondUserSchedulingCalendar(ctx, t, fixture.CalendarPath)
					if err := strictExpectProtectedAttendeeLimit(ctx, t, fixture.CalendarPath, fixture.Limit); err != nil {
						return err
					}
					if err := strictAttendeeLimitAllpropNote(ctx, t, fixture.CalendarPath); err != nil {
						return err
					}
					uid := fmt.Sprintf("strict-attendee-boundary-%x@caldavtest.local", t.Fixtures.RNG().Uint64())
					body := strictAttendeeLimitBody(uid, fixture.Organizer, fixture.Attendee, fixture.Limit, fixture.Limit)
					path := fixtures.JoinPath(fixture.CalendarPath, "boundary.ics")
					resp, err := strictPutSecondUserSchedulingObject(ctx, t, path, body)
					if err != nil {
						return err
					}
					if resp.Status != 201 {
						return fmt.Errorf("exact per-instance attendee limit PUT returned HTTP %d, want 201", resp.Status)
					}
					stored, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: path})
					if err != nil {
						return err
					}
					if stored.Status != 200 {
						return fmt.Errorf("exact per-instance attendee limit GET returned HTTP %d", stored.Status)
					}
					strictExpectAttendeeInstanceCounts(t, "stored exact-limit object", stored.Body, 2, fixture.Limit)
					after, err := strictDefaultCalendarObjectState(ctx, t)
					if err != nil {
						return err
					}
					added := strictTrackCalendarChanges(t, fixture.DeliveryState, after)
					if len(added) != 1 {
						t.Errorf("exact-limit scheduling PUT created %d attendee objects, want 1", len(added))
					} else if uids := strictICalProperties(after[added[0]], "UID"); len(uids) == 0 || uids[0].Value != uid {
						t.Errorf("delivered object UID properties = %+v, want %q", uids, uid)
					}
					return nil
				},
			},
			{
				ID: "19d.6-max-attendees-exceeded", Group: "strict-limits", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: strictRunAttendeeLimitExceeded,
			},
		},
	})
}
