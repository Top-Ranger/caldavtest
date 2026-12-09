package groups

import (
	"context"

	"caldavtest/internal/harness"
)

func itipBody(method, comp string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nMETHOD:" + method + "\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" + comp + "END:VCALENDAR\r\n")
}

func postOutbox(t *harness.T, ctx context.Context, body []byte) (int, error) {
	resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), body, map[string]string{
		"Content-Type": "text/calendar; charset=utf-8",
		"Originator":   "mailto:organizer@example.com",
		"Recipient":    "mailto:attendee@example.com",
	})
	if err != nil {
		return 0, err
	}
	return resp.Status, nil
}

// registerITIP wires roadmap section 14 (iTIP scheduling payload conformance,
// RFC 5546). Cases are added one roadmap test at a time.
func registerITIP(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "itip",
		Cases: []harness.Case{
			{
				ID: "14.1-request-full-props", Group: "itip", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					st, err := postOutbox(t, ctx, itipRequest("itip-14-1"))
					if err != nil {
						return err
					}
					t.ExpectStatusIn(st, 202, 204, 200)
					return nil
				},
			},
		},
	})
}
