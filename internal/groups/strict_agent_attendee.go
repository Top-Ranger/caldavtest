package groups

import (
	"context"
	"fmt"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictAgentUser2Inbox(ctx context.Context, t *harness.T) (string, error) {
	principal, err := user2Principal(ctx, t)
	if err != nil || principal == "" {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "PROPFIND", Path: principal,
		Body:    dav.PropfindBody(false, `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", fmt.Errorf("second-user inbox discovery returned HTTP %d", resp.Status)
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		if property := ms.Responses[i].Prop(); property != nil && property.ScheduleInboxURL.Href != "" {
			return strings.TrimSpace(property.ScheduleInboxURL.Href), nil
		}
	}
	return "", nil
}

func strictAgentAttendeeCreate(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, category, name, partstat string, recurring bool) (*strictAgentBaseline, error) {
	uid := fmt.Sprintf("strict-attendee-agent-%s-%x@caldavtest.local", name, t.Fixtures.RNG().Uint64())
	organizerLine := strictAgentPropertyLine("ORGANIZER", organizer, category)
	attendeeLine := strictForceSendParameter(strictSchedulingAgentProperty("ATTENDEE", attendee, "SERVER"), "PARTSTAT", partstat)
	body := strictAgentBody(uid, organizerLine, attendeeLine)
	if recurring {
		var err error
		body, err = strictAllowedChangeEditProperty(body, strictAllowedChangeTarget{component: "VEVENT"}, "RRULE", "add", "FREQ=DAILY;COUNT=3")
		if err != nil {
			return nil, err
		}
	}
	path := fixtures.JoinPath(calendar, strings.ToLower(name)+".ics")
	var wantMethods []string
	var options []strictAgentOperationOptions
	if strictAgentClass(category) == "SERVER" {
		wantMethods = []string{"REPLY"}
		options = append(options, strictAgentOperationOptions{optional: true, partstat: partstat})
	}
	resp, err := endpoint.operate(ctx, t, name, uid, wantMethods, func() (*client.Response, error) {
		return t.Client.Do(ctx, client.Request{
			Method: "PUT", Path: path, Body: body,
			Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
		})
	}, options...)
	if err != nil {
		return nil, err
	}
	if resp.Status != 201 {
		return nil, fmt.Errorf("%s: attendee create returned HTTP %d, want 201", name, resp.Status)
	}
	stored, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: path})
	if err != nil {
		return nil, err
	}
	if stored.Status != 200 {
		return nil, fmt.Errorf("%s: attendee source GET returned HTTP %d", name, stored.Status)
	}
	return &strictAgentBaseline{path: path, uid: uid, body: stored.Body}, nil
}

func strictAgentRunAttendeeCreate(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, category string) error {
	_, err := strictAgentAttendeeCreate(ctx, t, endpoint, calendar, organizer, attendee, category, "create-"+strings.ToLower(category), "ACCEPTED", false)
	return err
}

func strictAgentRunAttendeeModify(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, category, trigger string) error {
	name := "modify-" + trigger + "-" + strings.ToLower(category)
	baseline, err := strictAgentAttendeeCreate(ctx, t, endpoint, calendar, organizer, attendee, category, name+"-baseline", "NEEDS-ACTION", trigger == "exdate")
	if err != nil {
		return err
	}
	expectedPartstat := "ACCEPTED"
	var updated []byte
	if trigger == "partstat" {
		updated, err = strictForceSendSetParameter(baseline.body, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED")
	} else {
		expectedPartstat = "DECLINED"
		updated, err = strictAllowedChangeEditProperty(baseline.body, strictAllowedChangeTarget{component: "VEVENT"}, "EXDATE", "add", "20260203T090000Z")
	}
	if err != nil {
		return fmt.Errorf("%s: build modification: %w", name, err)
	}
	var wantMethods []string
	if strictAgentClass(category) == "SERVER" {
		wantMethods = []string{"REPLY"}
	}
	resp, err := endpoint.operate(ctx, t, name, baseline.uid, wantMethods, func() (*client.Response, error) {
		return t.Client.Do(ctx, client.Request{
			Method: "PUT", Path: baseline.path, Body: updated,
			Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
		})
	}, strictAgentOperationOptions{partstat: expectedPartstat})
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, name, resp, 200, 204) {
		return nil
	}
	stored, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: baseline.path})
	if err != nil {
		return err
	}
	if stored.Status != 200 {
		t.Errorf("%s: modified attendee source GET returned HTTP %d", name, stored.Status)
		return nil
	}
	if trigger == "partstat" {
		strictAllowedChangeExpectParameter(t, name, stored.Body, "ATTENDEE", attendee, "PARTSTAT", "ACCEPTED", true)
	} else {
		strictAllowedChangeExpectProperty(t, name, stored.Body, strictAllowedChangeTarget{component: "VEVENT"}, "EXDATE", []string{"20260203T090000Z"})
	}
	return nil
}

func strictAgentRunAttendeeRemove(ctx context.Context, t *harness.T, endpoint *strictAgentEndpoint, calendar, organizer, attendee, category string) error {
	name := "remove-" + strings.ToLower(category)
	baseline, err := strictAgentAttendeeCreate(ctx, t, endpoint, calendar, organizer, attendee, category, name+"-baseline", "ACCEPTED", false)
	if err != nil {
		return err
	}
	var wantMethods []string
	if strictAgentClass(category) == "SERVER" {
		wantMethods = []string{"REPLY"}
	}
	resp, err := endpoint.operate(ctx, t, name, baseline.uid, wantMethods, func() (*client.Response, error) {
		return t.Client.Do(ctx, client.Request{Method: "DELETE", Path: baseline.path})
	}, strictAgentOperationOptions{partstat: "DECLINED"})
	if err != nil {
		return err
	}
	if !strictExpectStatus(t, name, resp, 200, 204) {
		return nil
	}
	stored, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: baseline.path})
	if err != nil {
		return err
	}
	if stored.Status != 404 {
		t.Errorf("%s: removed attendee source GET returned HTTP %d, want 404", name, stored.Status)
	}
	return nil
}

func registerStrictAgentAttendee(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-attendee-agent",
		Cases: []harness.Case{
			{
				ID: "19d.14c-attendee-schedule-agent", Group: "strict-attendee-agent", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: strictSchedulingObjectRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					deliveryCleanup, deliveryErr := strictSchedulingDeliverySetup(ctx, t, "19d.14c")
					if deliveryErr != nil {
						return deliveryErr
					}
					defer deliveryCleanup()
					calendar, err := strictCreateDefaultCalendarFixture(ctx, t, "agent-attendee-matrix")
					if err != nil {
						return err
					}
					organizer, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if organizer == "" || len(t.Feats.CalendarUserAddresses) == 0 {
						return fmt.Errorf("scheduling user addresses are required: %w", fixtures.ErrUnsupported)
					}
					inbox, err := strictAgentUser2Inbox(ctx, t)
					if err != nil {
						return err
					}
					if inbox == "" {
						return fmt.Errorf("second-user scheduling inbox is required: %w", fixtures.ErrUnsupported)
					}
					attendee := t.Feats.CalendarUserAddresses[0]
					var added []string
					trackSecond := func(href string) { added = append(added, href) }
					defer func() {
						errs := harness.RunCleanup(ctx, "attendee-agent organizer cleanup", 20*time.Second, func(cleanupCtx context.Context) []error {
							var errs []error
							for _, href := range added {
								resp, err := t.Client2.Do(cleanupCtx, client.Request{Method: "DELETE", Path: strictDefaultCalendarRequestPath(href)})
								if err != nil {
									errs = append(errs, fmt.Errorf("attendee-agent organizer cleanup %s: %w", href, err))
								} else if resp.Status != 204 && resp.Status != 404 {
									errs = append(errs, fmt.Errorf("attendee-agent organizer cleanup %s returned HTTP %d", href, resp.Status))
								}
							}
							return errs
						})
						for _, err := range errs {
							t.Errorf("%v", err)
						}
					}()
					endpoint := &strictAgentEndpoint{client: t.Client2, inbox: inbox, secondUser: true, trackSecond: trackSecond, attendee: attendee}
					for _, category := range strictAgentCategories() {
						if err := strictAgentRunAttendeeCreate(ctx, t, endpoint, calendar, organizer, attendee, category); err != nil {
							return err
						}
						for _, trigger := range []string{"partstat", "exdate"} {
							if err := strictAgentRunAttendeeModify(ctx, t, endpoint, calendar, organizer, attendee, category, trigger); err != nil {
								return err
							}
						}
						if err := strictAgentRunAttendeeRemove(ctx, t, endpoint, calendar, organizer, attendee, category); err != nil {
							return err
						}
					}
					return nil
				},
			},
		},
	})
}
