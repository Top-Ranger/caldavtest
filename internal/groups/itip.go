package groups

import (
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

func itipBody(method, comp string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nMETHOD:" + method + "\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" + comp + "END:VCALENDAR\r\n")
}

func postOutboxResponse(t *harness.T, ctx context.Context, body []byte) (*client.Response, error) {
	return schedPost(ctx, t, outbox(t), body, nil)
}

func postOutbox(t *harness.T, ctx context.Context, body []byte) (int, error) {
	resp, err := postOutboxResponse(t, ctx, body)
	if err != nil {
		return 0, err
	}
	if err := skipGeneralOutboxProfile(resp); err != nil {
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
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					st, err := postOutbox(t, ctx, itipRequest("itip-14-1"))
					if err != nil {
						return err
					}
					expectSchedulingSuccess(t, "iTIP scheduling POST", st)
					return nil
				},
			},
			{
				ID: "14.2-request-missing-organizer-uid", Group: "itip", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					noOrg := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-2\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nATTENDEE:{OTHER}\r\nSUMMARY:Missing organizer\r\nEND:VEVENT\r\n")
					noUID := itipBody("REQUEST", "BEGIN:VEVENT\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nSUMMARY:Missing UID\r\nEND:VEVENT\r\n")
					for _, b := range [][]byte{noOrg, noUID} {
						resp, err := postOutboxResponse(t, ctx, b)
						if err != nil {
							return err
						}
						strictNon2xx(t, "REQUEST missing required properties", resp)
					}
					return nil
				},
			},
			{
				ID: "14.3-reply-with-partstat", Group: "itip", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REPLY", "BEGIN:VEVENT\r\nUID:itip-14-3\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:{OTHER}\r\nATTENDEE;PARTSTAT=ACCEPTED:{SELF}\r\nEND:VEVENT\r\n")
					st, err := postOutbox(t, ctx, body)
					if err != nil {
						return err
					}
					expectSchedulingSuccess(t, "iTIP scheduling POST", st)
					return nil
				},
			},
			{
				ID: "14.4-reply-missing-attendee", Group: "itip", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REPLY", "BEGIN:VEVENT\r\nUID:itip-14-4\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:{OTHER}\r\nEND:VEVENT\r\n")
					resp, err := postOutboxResponse(t, ctx, body)
					if err != nil {
						return err
					}
					strictNon2xx(t, "invalid iTIP scheduling message", resp)
					return nil
				},
			},
			{
				ID: "14.5-cancel", Group: "itip", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					cancel := itipBody("CANCEL", "BEGIN:VEVENT\r\nUID:itip-14-5\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nSEQUENCE:1\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nEND:VEVENT\r\n")
					for _, b := range [][]byte{cancel} {
						st, err := postOutbox(t, ctx, b)
						if err != nil {
							return err
						}
						expectSchedulingSuccess(t, "iTIP scheduling POST", st)
					}
					return nil
				},
			},
			{
				ID: "14.6-counter-missing-props", Group: "itip", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					base := "BEGIN:VEVENT\r\nUID:itip-14-6\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T100000Z\r\nORGANIZER:{OTHER}\r\nSEQUENCE:1\r\nSUMMARY:Counter proposal\r\nEND:VEVENT\r\n"
					for _, property := range []string{
						"UID:itip-14-6\r\n",
						"DTSTAMP:20260101T000000Z\r\n",
						"DTSTART:20260202T100000Z\r\n",
						"ORGANIZER:{OTHER}\r\n",
						"SUMMARY:Counter proposal\r\n",
					} {
						body := itipBody("COUNTER", strings.Replace(base, property, "", 1))
						resp, err := postOutboxResponse(t, ctx, body)
						if err != nil {
							return err
						}
						strictNon2xx(t, "COUNTER missing "+strings.TrimSuffix(property, "\r\n"), resp)
					}
					return nil
				},
			},
			{
				ID: "14.7-method-content-mismatch", Group: "itip", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REQUEST", "BEGIN:VJOURNAL\r\nUID:itip-14-7\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T000000Z\r\nORGANIZER:{SELF}\r\nDESCRIPTION:Valid journal data with an invalid method\r\nEND:VJOURNAL\r\n")
					resp, err := postOutboxResponse(t, ctx, body)
					if err != nil {
						return err
					}
					strictNon2xx(t, "invalid iTIP scheduling message", resp)
					return nil
				},
			},
			{
				ID: "14.8-dtend-xor-duration", Group: "itip", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					dtend := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-8a\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nSUMMARY:DTEND control\r\nEND:VEVENT\r\n")
					dur := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-8b\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDURATION:PT1H\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nSUMMARY:DURATION control\r\nEND:VEVENT\r\n")
					for _, b := range [][]byte{dtend, dur} {
						st, err := postOutbox(t, ctx, b)
						if err != nil {
							return err
						}
						expectSchedulingSuccess(t, "iTIP scheduling POST", st)
					}
					return nil
				},
			},
			{
				ID: "14.9-dtend-and-duration", Group: "itip", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REQUEST", "BEGIN:VEVENT\r\nUID:itip-14-9\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nDURATION:PT1H\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nSUMMARY:Invalid DTEND and DURATION\r\nEND:VEVENT\r\n")
					resp, err := postOutboxResponse(t, ctx, body)
					if err != nil {
						return err
					}
					strictNon2xx(t, "invalid iTIP scheduling message", resp)
					return nil
				},
			},
			{
				ID: "14.10-freebusy-periods", Group: "itip", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := itipBody("REPLY", "BEGIN:VFREEBUSY\r\nUID:itip-14-10\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{OTHER}\r\nATTENDEE:{SELF}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nFREEBUSY:20260202T090000Z/20260202T100000Z,20260202T140000Z/PT30M\r\nEND:VFREEBUSY\r\n")
					resp, err := postOutboxResponse(t, ctx, body)
					if err != nil {
						return err
					}
					if err := skipGeneralOutboxProfile(resp); err != nil {
						return err
					}
					expectSchedulingSuccess(t, "optional REPLY/VFREEBUSY outbox profile", resp.Status)
					return nil
				},
			},
		},
	})
}
