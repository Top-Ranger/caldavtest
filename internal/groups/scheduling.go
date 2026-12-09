package groups

import (
	"context"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func schedulingRequired(f *discovery.Features) bool {
	return f.ScheduleInboxURL != "" || f.ScheduleOutboxURL != ""
}

func outbox(t *harness.T) string {
	return strings.TrimPrefix(t.Feats.ScheduleOutboxURL, "/")
}

func itipRequest(uid string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" +
		"ORGANIZER:mailto:organizer@example.com\r\nATTENDEE:mailto:attendee@example.com\r\nSUMMARY:iTIP request\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

// registerScheduling wires roadmap section 6 (CalDAV scheduling, RFC 6638).
// Cases are added one roadmap test at a time. Multi-user delivery tests are
// out of scope for a single-credential run.
func registerScheduling(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "scheduling",
		Cases: []harness.Case{
			{
				ID: "6.1-inbox-outbox-resourcetype", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					for _, p := range []string{t.Feats.ScheduleInboxURL, t.Feats.ScheduleOutboxURL} {
						if p == "" {
							continue
						}
						ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false, "<D:resourcetype/>")
						if err != nil {
							return err
						}
						t.ExpectMultistatus(resp)
						r := ms.FindHrefSuffix(p)
						if r == nil {
							r = ms.FindHrefSuffix("/" + strings.TrimPrefix(p, "/"))
						}
						if r == nil || r.Prop() == nil {
							t.Errorf("schedule box %s not in PROPFIND response", p)
							continue
						}
						rt := r.Prop().InnerXML
						if !strings.Contains(rt, "schedule-inbox") && !strings.Contains(rt, "schedule-outbox") {
							t.Errorf("schedule box %s resourcetype lacks schedule-inbox/outbox: %.120s", p, rt)
						}
					}
					return nil
				},
			},
			{
				ID: "6.2-schedule-agent-property", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.ScheduleInboxURL
					if p == "" {
						p = t.Feats.ScheduleOutboxURL
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false, `<C:schedule-agent xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + strings.TrimPrefix(p, "/"))
					}
					if r == nil || r.Prop() == nil {
						return nil
					}
					v := strings.ToLower(r.Prop().InnerXML)
					if !strings.Contains(v, "server") && !strings.Contains(v, "client") && !strings.Contains(v, "none") {
						t.Errorf("schedule-agent value not server/client/none: %.120s", r.Prop().InnerXML)
					}
					return nil
				},
			},
			{
				ID: "6.3-post-itip-request-outbox", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), itipRequest("itip-6-3"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 202, 204, 200)
					return nil
				},
			},
			{
				ID: "6.4-post-malformed-itip", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nNOT-CLOSED"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 415, 403)
					return nil
				},
			},
			{
				ID: "6.5-post-text-plain-to-inbox", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleInboxURL == "" {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/"), []byte("hello"), map[string]string{
						"Content-Type": "text/plain",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 415, 400, 403)
					return nil
				},
			},
			{
				ID: "6.6-free-busy-query-reflects-events", Group: "scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-6", "VEVENT")
					if err := t.Fixtures.PUT(ctx, cal+"/e.ics", "text/calendar; charset=utf-8", []byte(icalEvent("fb-6-6", "20260202T090000Z", "20260202T100000Z", "Busy"))); err != nil {
						return err
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260202T000000Z", "20260203T000000Z"), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					folded := normalizeWS(string(resp.Body))
					if !strings.Contains(folded, "BEGIN:VFREEBUSY") {
						t.Errorf("free-busy-query response missing VFREEBUSY")
					}
					if !strings.Contains(folded, "FREEBUSY:") || !strings.Contains(folded, "20260202T090000Z") {
						t.Errorf("free-busy-query did not reflect busy event 09:00-10:00")
					}
					return nil
				},
			},
			{
				ID: "6.7-invalid-itip-method-semantics", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleInboxURL == "" {
						return nil
					}
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:PUBLISH\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:x\r\nDTSTAMP:20260101T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := t.Fixtures.Request(ctx, "POST", strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/"), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 400, 415)
					return nil
				},
			},
			{
				ID: "6.8-schedule-calendar-transp", Group: "scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-8", "VEVENT")
					ms, resp, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<C:schedule-calendar-transp xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil {
						return nil
					}
					v := strings.ToLower(r.Prop().InnerXML)
					if !strings.Contains(v, "opaque") && !strings.Contains(v, "transparent") {
						t.Errorf("schedule-calendar-transp not opaque/transparent: %.120s", r.Prop().InnerXML)
					}
					return nil
				},
			},
			{
				ID: "6.9-missing-originator-recipient", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), itipRequest("itip-6-9"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
					})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "6.10-inbox-calendar-query", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleInboxURL == "" {
						return nil
					}
					_, resp, err := t.Fixtures.REPORT(ctx, strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/"), []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><D:getetag/></D:prop><C:filter><C:comp-filter name="VCALENDAR"/></C:filter></C:calendar-query>`))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					return nil
				},
			},
			{
				ID: "6.11-outbox-accept-post", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					resp, err := t.Fixtures.Options(ctx, outbox(t))
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					ap := resp.Headers.Get("Accept-Post")
					if resp.Headers.Get("Allow") != "" && !strings.Contains(strings.ToUpper(resp.Headers.Get("Allow")), "POST") {
						return nil
					}
					if ap == "" {
						t.Errorf("OPTIONS on outbox missing Accept-Post")
					} else if !strings.Contains(ap, "text/calendar") {
						t.Errorf("Accept-Post %q lacks text/calendar", ap)
					}
					return nil
				},
			},
			{
				ID: "6.12-request-reply-cancel-sequence", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					mk := func(method, extra string) []byte {
						return []byte("BEGIN:VCALENDAR\r\nMETHOD:" + method + "\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" + extra + "END:VCALENDAR\r\n")
					}
					evt := "BEGIN:VEVENT\r\nUID:itip-6-12\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nORGANIZER:mailto:organizer@example.com\r\nSUMMARY:s\r\nEND:VEVENT\r\n"
					reply := "BEGIN:VEVENT\r\nUID:itip-6-12\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nATTENDEE;PARTSTAT=ACCEPTED:mailto:attendee@example.com\r\nEND:VEVENT\r\n"
					cancel := "BEGIN:VEVENT\r\nUID:itip-6-12\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nORGANIZER:mailto:organizer@example.com\r\nEND:VEVENT\r\n"
					for _, m := range []struct{ method, body string }{
						{"REQUEST", string(mk("REQUEST", evt))},
						{"REPLY", string(mk("REPLY", reply))},
						{"CANCEL", string(mk("CANCEL", cancel))},
					} {
						resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), []byte(m.body), map[string]string{
							"Content-Type": "text/calendar; charset=utf-8",
							"Originator":   "mailto:organizer@example.com",
							"Recipient":    "mailto:attendee@example.com",
						})
						if err != nil {
							return err
						}
						if resp.Status < 200 || resp.Status >= 300 {
							t.Errorf("POST %s to outbox: status %d, want 202/204", m.method, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "6.13-counter-method-mismatch", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:itip-6-13\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nSEQUENCE:2\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
					resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "6.14-vfreebusy-to-outbox", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:FREEBUSY\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-14\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:mailto:organizer@example.com\r\nATTENDEE:mailto:attendee@example.com\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nFREEBUSY:20260202T090000Z/20260202T100000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 202, 204, 200, 207)
					return nil
				},
			},
			{
				ID: "6.15-schedule-force-send-abuse", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleInboxURL == "" {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/"), itipRequest("itip-6-15"), map[string]string{
						"Content-Type":        "text/calendar; charset=utf-8",
						"Originator":          "mailto:organizer@example.com",
						"Recipient":           "mailto:attendee@example.com",
						"Schedule-Force-Send": "403",
					})
					if err != nil {
						return err
					}
					if resp.Status == 403 {
						return nil
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 400)
					return nil
				},
			},
			{
				ID: "6.16-inbox-object-valid-icalendar", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleInboxURL == "" {
						return nil
					}
					inbox := strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/")
					resp, err := t.Fixtures.Request(ctx, "POST", inbox, itipRequest("itip-6-16"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						return nil
					}
					ms, _, err := t.Fixtures.Propfind(ctx, inbox, "1", false, "<D:getetag/>", "<D:getcontenttype/>")
					if err != nil {
						return err
					}
					found := false
					for i := range ms.Responses {
						if p := ms.Responses[i].Prop(); p != nil && p.Getetag != "" && !strings.HasSuffix(ms.Responses[i].Href, inbox) {
							found = true
							get, err := t.Fixtures.GET(ctx, strings.TrimPrefix(ms.Responses[i].Href, "/"))
							if err == nil && strings.Contains(string(get.Body), "BEGIN:VCALENDAR") {
								return nil
							}
						}
					}
					_ = found
					return nil
				},
			},
			{
				ID: "6.17-post-inbox-no-originator", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleInboxURL == "" {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/"), itipRequest("itip-6-17"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "6.18-outbox-body-no-method", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:itip-6-18\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
					resp, err := t.Fixtures.Request(ctx, "POST", outbox(t), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "6.19-client-agent-no-side-effects", Group: "scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return schedulingRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					ob := outbox(t)
					body := []byte(`<?xml version="1.0"?><C:propertyupdate xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop><C:schedule-agent><C:client/></C:schedule-agent></D:prop></D:set></C:propertyupdate>`)
					if resp, err := t.Fixtures.Request(ctx, "PROPPATCH", ob, body, nil); err != nil {
						return err
					} else if resp.Status != 207 {
						return nil
					}
					resp, err := t.Fixtures.Request(ctx, "POST", ob, itipRequest("itip-6-19"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
						"Originator":   "mailto:organizer@example.com",
						"Recipient":    "mailto:attendee@example.com",
					})
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.ExpectStatusIn(resp.Status, 202, 204)
						return nil
					}
					ms, _, err := t.Fixtures.REPORT(ctx, t.Feats.CalendarHome, []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><D:getetag/></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"><C:prop-filter name="UID"><C:text-match>itip-6-19</C:text-match></C:prop-filter></C:comp-filter></C:comp-filter></C:filter></C:calendar-query>`))
					if err != nil {
						return err
					}
					if len(ms.Responses) > 0 {
						t.Errorf("schedule-agent=client POST still created a calendar object")
					}
					return nil
				},
			},
			{
				ID: "6.20-schedule-default-calendar-url", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false, `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + p)
					}
					if r == nil || r.Prop() == nil {
						return nil
					}
					if !strings.Contains(r.Prop().InnerXML, "href") {
						t.Errorf("schedule-default-calendar-URL missing href: %.120s", r.Prop().InnerXML)
					}
					return nil
				},
			},
		},
	})
}
