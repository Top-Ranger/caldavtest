package groups

import (
	"context"
	"strings"

	"caldavtest/internal/client"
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

func outboxRequired(f *discovery.Features) bool {
	return f.ScheduleOutboxURL != "" && len(f.CalendarUserAddresses) > 0
}

func inboxRequired(f *discovery.Features) bool { return f.ScheduleInboxURL != "" }

// schedPost POSTs an iTIP message to a scheduling collection. {SELF} in the
// body is replaced by the outbox owner's calendar user address (required by
// RFC 6638 §5.2.2 valid-organizer) and {OTHER} by an external recipient.
func schedPost(ctx context.Context, t *harness.T, target string, body []byte, hdr map[string]string) (*client.Response, error) {
	self := ""
	if len(t.Feats.CalendarUserAddresses) > 0 {
		self = t.Feats.CalendarUserAddresses[0]
	}
	b := strings.ReplaceAll(string(body), "{SELF}", self)
	b = strings.ReplaceAll(b, "{OTHER}", "mailto:caldavtest-recipient@example.invalid")
	h := map[string]string{"Content-Type": "text/calendar; charset=utf-8"}
	for k, v := range hdr {
		h[k] = v
	}
	return t.Fixtures.Request(ctx, "POST", target, []byte(b), h)
}

func itipRequest(uid string) []byte {
	return []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\n" +
		"BEGIN:VEVENT\r\nUID:" + uid + "\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\n" +
		"ORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nSUMMARY:iTIP request\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
}

// schedObj returns a scheduling object with the {SELF}/{OTHER} placeholders
// substituted, for PUT of a scheduling object into a calendar collection
// (schedPost does the same substitution but targets the scheduling outbox).
// Per RFC 4791 Section 4.1 (kept by RFC 6638 Section 3.2.1), stored calendar
// object resources MUST NOT specify the METHOD property, so it is left out.
func schedObj(t *harness.T, uid string) []byte {
	self := ""
	if len(t.Feats.CalendarUserAddresses) > 0 {
		self = t.Feats.CalendarUserAddresses[0]
	}
	b := strings.ReplaceAll(string(itipRequest(uid)), "METHOD:REQUEST\r\n", "")
	b = strings.ReplaceAll(b, "{SELF}", self)
	return []byte(strings.ReplaceAll(b, "{OTHER}", "mailto:caldavtest-recipient@example.invalid"))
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
				ID: "6.2-calendar-user-address-set", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: schedulingRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 6638 §2.4.1: principals that take part in scheduling expose
					// CALDAV:calendar-user-address-set. (SCHEDULE-AGENT is an iCalendar
					// parameter, not a WebDAV property.)
					if t.Feats.CurrentPrincipal == "" {
						return nil
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(t.Feats.CurrentPrincipal, "/"), "0", false, `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, "href") {
								return nil
							}
						}
					}
					t.Errorf("principal has scheduling collections but no calendar-user-address-set")
					return nil
				},
			},
			{
				ID: "6.3-post-itip-request-outbox", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					resp, err := schedPost(ctx, t, outbox(t), itipRequest("itip-6-3"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
					})
					if err != nil {
						return err
					}
					expectEventITIPPost(t, resp.Status, "REQUEST")
					return nil
				},
			},
			{
				ID: "6.4-post-malformed-itip", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					resp, err := schedPost(ctx, t, outbox(t), []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nNOT-CLOSED"), map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 415, 403)
					return nil
				},
			},
			{
				ID: "6.5-post-text-plain-to-outbox", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := schedPost(ctx, t, outbox(t), []byte("hello"), map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 415)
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
					if !hasFreeBusyProp(folded) || !strings.Contains(folded, "20260202T090000Z") {
						t.Errorf("free-busy-query did not reflect busy event 09:00-10:00")
					}
					return nil
				},
			},
			{
				ID: "6.7-invalid-itip-method-semantics", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 5546 §3.3.2: CANCEL is not defined for VFREEBUSY.
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:CANCEL\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-7\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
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
					if r == nil {
						return nil
					}
					var prop *dav.Prop
					for i := range r.Propstats {
						if strings.Contains(r.Propstats[i].Status, "200") {
							prop = &r.Propstats[i].Prop
						}
					}
					if prop == nil {
						// RFC 6638 §9.1: SHOULD be defined; when absent, opaque is assumed.
						return nil
					}
					v := strings.ToLower(prop.InnerXML)
					if !strings.Contains(v, "opaque") && !strings.Contains(v, "transparent") {
						t.Errorf("schedule-calendar-transp not opaque/transparent: %.120s", prop.InnerXML)
					}
					return nil
				},
			},
			{
				ID: "6.9-organizer-not-owner-403", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 6638 §5.2.2 valid-organizer: ORGANIZER must be one of the
					// outbox owner's calendar user addresses.
					body := strings.ReplaceAll(string(itipRequest("itip-6-9")), "{SELF}", "{OTHER}")
					resp, err := schedPost(ctx, t, outbox(t), []byte(body), nil)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 403)
					return nil
				},
			},
			{
				ID: "6.10-inbox-calendar-query", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: inboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleInboxURL == "" {
						return nil
					}
					_, resp, err := t.Fixtures.REPORT(ctx, strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/"), "1", []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><D:getetag/></D:prop><C:filter><C:comp-filter name="VCALENDAR"/></C:filter></C:calendar-query>`))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					return nil
				},
			},
			{
				ID: "6.11-outbox-allows-post", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					resp, err := t.Fixtures.Options(ctx, outbox(t))
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					if a := strings.Join(resp.Headers.Values("Allow"), ","); a != "" && !strings.Contains(strings.ToUpper(a), "POST") {
						t.Errorf("OPTIONS on scheduling outbox: Allow %q lacks POST", a)
					}
					return nil
				},
			},
			{
				ID: "6.12-request-reply-cancel-sequence", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					mk := func(method, extra string) string {
						return "BEGIN:VCALENDAR\r\nMETHOD:" + method + "\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\n" + extra + "END:VCALENDAR\r\n"
					}
					base := "BEGIN:VEVENT\r\nUID:itip-6-12\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\n"
					// REQUEST and CANCEL are sent by the organizer (the outbox owner);
					// a REPLY is sent by an attendee, so the roles are swapped for it.
					req := mk("REQUEST", base+"DTEND:20260202T100000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nSUMMARY:s\r\nEND:VEVENT\r\n")
					reply := mk("REPLY", base+"ORGANIZER:{OTHER}\r\nATTENDEE;PARTSTAT=ACCEPTED:{SELF}\r\nEND:VEVENT\r\n")
					cancel := mk("CANCEL", base+"SEQUENCE:1\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nEND:VEVENT\r\n")
					for _, m := range []struct{ method, body string }{{"REQUEST", req}, {"REPLY", reply}, {"CANCEL", cancel}} {
						resp, err := schedPost(ctx, t, outbox(t), []byte(m.body), nil)
						if err != nil {
							return err
						}
						expectEventITIPPost(t, resp.Status, m.method)
					}
					return nil
				},
			},
			{
				ID: "6.13-counter-method-mismatch", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:itip-6-13\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nSEQUENCE:2\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 409, 415)
					return nil
				},
			},
			{
				ID: "6.14-vfreebusy-to-outbox", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 5546 §3.3.1: a free/busy request is METHOD:REQUEST with a VFREEBUSY.
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-14\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 204)
					return nil
				},
			},
			{
				ID: "6.18-outbox-body-no-method", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					if t.Feats.ScheduleOutboxURL == "" {
						return nil
					}
					body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VEVENT\r\nUID:itip-6-18\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403, 409, 415)
					return nil
				},
			},
			{
				ID: "6.20-schedule-default-calendar-url", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: inboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 6638 §9.2: defined on the scheduling Inbox collection.
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(t.Feats.ScheduleInboxURL, "/"), "0", false, `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if strings.Contains(ps.Status, "200") && !strings.Contains(ps.Prop.InnerXML, "href") {
								t.Errorf("schedule-default-calendar-URL missing href: %.120s", ps.Prop.InnerXML)
							}
						}
					}
					return nil
				},
			},
			{
				ID: "6.21-put-scheduling-object-schedule-tag", Group: "scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-21", "VEVENT")
					obj := cal + "/sched.ics"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-21"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					tag := strings.Trim(strings.TrimSpace(resp.Headers.Get("Schedule-Tag")), `"`)
					if tag == "" {
						t.Errorf("PUT of scheduling object (ORGANIZER+ATTENDEE) returned no Schedule-Tag header")
						return nil
					}
					ms, _, err := t.Fixtures.Propfind(ctx, obj, "0", false, `<C:schedule-tag xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || r.Prop() == nil {
						t.Errorf("no prop for /%s", obj)
						return nil
					}
					inner := r.Prop().InnerXML
					if i := strings.Index(inner, ">"); i >= 0 {
						inner = inner[i+1:]
					}
					if i := strings.LastIndex(inner, "<"); i >= 0 {
						inner = inner[:i]
					}
					propTag := strings.Trim(strings.TrimSpace(inner), `"`)
					if propTag == "" || propTag != tag {
						t.Errorf("schedule-tag property %q != Schedule-Tag header %q", propTag, tag)
					}
					return nil
				},
			},
			{
				ID: "6.22-put-if-schedule-tag-match-current", Group: "scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-22", "VEVENT")
					obj := cal + "/sched.ics"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-22"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					tag := strings.TrimSpace(resp.Headers.Get("Schedule-Tag"))
					if tag == "" {
						return nil
					}
					resp2, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-22"), map[string]string{
						"Content-Type":          "text/calendar; charset=utf-8",
						"If-Schedule-Tag-Match": tag,
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp2.Status, 200, 204)
					return nil
				},
			},
			{
				ID: "6.23-put-stale-schedule-tag-412", Group: "scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-23", "VEVENT")
					obj := cal + "/sched.ics"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-23"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					resp2, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-23"), map[string]string{
						"Content-Type":          "text/calendar; charset=utf-8",
						"If-Schedule-Tag-Match": `"stale-tag-0000"`,
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp2.Status, 412)
					return nil
				},
			},
			{
				ID: "6.24-proppatch-schedule-tag-403", Group: "scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-24", "VEVENT")
					obj := cal + "/sched.ics"
					if _, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-24"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"}); err != nil {
						return err
					}
					// RFC 6638 §9.3: schedule-tag is a protected property
					body := dav.PropPatchSetBody(`<C:schedule-tag xmlns:C="urn:ietf:params:xml:ns:caldav">"forged"</C:schedule-tag>`)
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", obj, body, nil)
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						ok := false
						ms, perr := dav.ParseMultistatus(resp.Body)
						if perr != nil {
							t.Errorf("207 body not multistatus: %v", perr)
							return nil
						}
						for _, r := range ms.Responses {
							for _, ps := range r.Propstats {
								if strings.Contains(ps.Status, "403") {
									ok = true
								}
							}
						}
						if !ok {
							t.Errorf("207 without 403 propstat for protected schedule-tag")
						}
					} else if resp.Status != 403 && resp.Status != 409 {
						t.Errorf("status: got %d, want 207-with-403-propstat or 403/409", resp.Status)
					}
					return nil
				},
			},
			{
				ID: "6.25-delete-if-schedule-tag-match", Group: "scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-25", "VEVENT")
					obj := cal + "/sched.ics"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-25"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					tag := strings.TrimSpace(resp.Headers.Get("Schedule-Tag"))
					if tag == "" {
						return nil
					}
					del, err := t.Fixtures.Request(ctx, "DELETE", obj, nil, map[string]string{"If-Schedule-Tag-Match": tag})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(del.Status, 200, 204)
					t.Fixtures.Track(obj)
					return nil
				},
			},
		},
	})
}
