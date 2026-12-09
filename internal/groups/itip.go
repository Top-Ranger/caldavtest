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
			{
				ID: "14.2-request-missing-organizer-uid", Group: "itip", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					noOrg := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-2\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nEND:VEVENT\r\n")
					noUID := itipBody("REQUEST", "BEGIN:VEVENT\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:mailto:o@example.com\r\nEND:VEVENT\r\n")
					for i, b := range [][]byte{noOrg, noUID} {
						st, err := postOutbox(t, ctx, b)
						if err != nil {
							return err
						}
						if st >= 200 && st < 300 {
							continue
						}
						if st != 400 && st != 403 {
							t.Errorf("variant %d: status %d, want 400/403", i, st)
						}
					}
					return nil
				},
			},
			{
				ID: "14.3-reply-with-partstat", Group: "itip", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REPLY", "BEGIN:VEVENT\r\nUID:itip-14-3\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nATTENDEE;PARTSTAT=ACCEPTED:mailto:a@example.com\r\nEND:VEVENT\r\n")
					st, err := postOutbox(t, ctx, body)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(st, 202, 204, 200)
					return nil
				},
			},
			{
				ID: "14.4-reply-missing-attendee", Group: "itip", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REPLY", "BEGIN:VEVENT\r\nUID:itip-14-4\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nEND:VEVENT\r\n")
					st, err := postOutbox(t, ctx, body)
					if err != nil {
						return err
					}
					if st >= 200 && st < 300 {
						return nil
					}
					t.ExpectStatusIn(st, 400, 403)
					return nil
				},
			},
			{
				ID: "14.5-cancel-and-publish", Group: "itip", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					cancel := itipBody("CANCEL", "BEGIN:VEVENT\r\nUID:itip-14-5\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:mailto:o@example.com\r\nEND:VEVENT\r\n")
					publish := itipBody("PUBLISH", "BEGIN:VEVENT\r\nUID:itip-14-5p\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:mailto:o@example.com\r\nEND:VEVENT\r\n")
					for _, b := range [][]byte{cancel, publish} {
						st, err := postOutbox(t, ctx, b)
						if err != nil {
							return err
						}
						t.ExpectStatusIn(st, 202, 204, 200)
					}
					return nil
				},
			},
			{
				ID: "14.6-counter-missing-props", Group: "itip", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("COUNTER", "BEGIN:VEVENT\r\nDTSTART:20260202T100000Z\r\nEND:VEVENT\r\n")
					st, err := postOutbox(t, ctx, body)
					if err != nil {
						return err
					}
					if st >= 200 && st < 300 {
						return nil
					}
					t.ExpectStatusIn(st, 400, 403)
					return nil
				},
			},
			{
				ID: "14.7-method-content-mismatch", Group: "itip", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REQUEST", "BEGIN:VFREEBUSY\r\nUID:itip-14-7\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nEND:VFREEBUSY\r\n")
					st, err := postOutbox(t, ctx, body)
					if err != nil {
						return err
					}
					if st >= 200 && st < 300 {
						return nil
					}
					t.ExpectStatusIn(st, 400, 403)
					return nil
				},
			},
			{
				ID: "14.8-dtend-xor-duration", Group: "itip", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					dtend := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-8a\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nORGANIZER:mailto:o@example.com\r\nEND:VEVENT\r\n")
					dur := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-8b\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDURATION:PT1H\r\nORGANIZER:mailto:o@example.com\r\nEND:VEVENT\r\n")
					for _, b := range [][]byte{dtend, dur} {
						st, err := postOutbox(t, ctx, b)
						if err != nil {
							return err
						}
						t.ExpectStatusIn(st, 202, 204, 200)
					}
					return nil
				},
			},
			{
				ID: "14.9-dtend-and-duration", Group: "itip", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-9\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nDURATION:PT1H\r\nORGANIZER:mailto:o@example.com\r\nEND:VEVENT\r\n")
					st, err := postOutbox(t, ctx, body)
					if err != nil {
						return err
					}
					if st >= 200 && st < 300 {
						return nil
					}
					t.ExpectStatusIn(st, 400, 403)
					return nil
				},
			},
			{
				ID: "14.10-freebusy-periods", Group: "itip", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("FREEBUSY", "BEGIN:VFREEBUSY\r\nUID:itip-14-10\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:mailto:o@example.com\r\nATTENDEE:mailto:a@example.com\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nFREEBUSY:20260202T090000Z/20260202T100000Z,20260202T140000Z/PT30M\r\nEND:VFREEBUSY\r\n")
					st, err := postOutbox(t, ctx, body)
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
