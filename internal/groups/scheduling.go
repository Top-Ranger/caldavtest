package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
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

func strictScheduleTagValue(t *harness.T, label, value string) string {
	raw := strings.TrimSpace(value)
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		t.Errorf("%s: schedule tag %q is not a quoted opaque-tag", label, value)
		return ""
	}
	tag := raw[1 : len(raw)-1]
	if tag == "" {
		t.Errorf("%s: empty schedule tag", label)
	}
	return tag
}

func scheduleTagProperty(ctx context.Context, t *harness.T, obj string) (string, error) {
	_, resp, err := t.Fixtures.Propfind(ctx, obj, "0", false, `<C:schedule-tag xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return "", err
	}
	strictExpectStatus(t, "schedule-tag PROPFIND", resp, 207)
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("schedule-tag PROPFIND for %s: malformed XML: %v", obj, err)
		return "", nil
	}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if !strings.HasSuffix(strictHrefPath(href), strictHrefPath("/"+obj)) {
			continue
		}
		for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
			status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
			code, statusErr := dav.StatusCode(status)
			if statusErr != nil || code != 200 {
				continue
			}
			prop := strictXMLFirst(propstat, davNamespace, "prop")
			node := strictXMLFirst(prop, caldavNamespace, "schedule-tag")
			if node == nil {
				continue
			}
			return strictScheduleTagValue(t, "schedule-tag property", strictXMLText(node)), nil
		}
	}
	t.Errorf("schedule-tag property missing from successful PROPFIND for %s", obj)
	return "", nil
}

func strictScheduleTagHeader(t *harness.T, label string, resp *client.Response, propertyTag string) string {
	tag := strictScheduleTagValue(t, label+" Schedule-Tag header", resp.Headers.Get("Schedule-Tag"))
	if tag == "" {
		return ""
	}
	if propertyTag == "" {
		t.Errorf("%s: cannot compare Schedule-Tag with a missing property", label)
		return tag
	}
	if tag != propertyTag {
		t.Errorf("%s: Schedule-Tag header %q != property %q", label, tag, propertyTag)
	}
	return tag
}

func expectSchedulingSuccess(t *harness.T, label string, status int) {
	if status < 200 || status >= 300 {
		t.Errorf("%s: status %d, want 2xx", label, status)
	}
}

func skipGeneralOutboxProfile(resp *client.Response) error {
	switch resp.Status {
	case 400, 403, 405, 501:
		return fmt.Errorf("general scheduling POST profile returned HTTP %d: %w", resp.Status, fixtures.ErrUnsupported)
	default:
		return nil
	}
}

func skipGeneralOutboxNegativeProfile(resp *client.Response) error {
	if resp.Status == 400 {
		return nil
	}
	return skipGeneralOutboxProfile(resp)
}

// schedPost POSTs an iTIP message to a scheduling collection. {SELF} in the
// body is replaced by the outbox owner's calendar user address and {OTHER} by
// an external recipient.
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
					// CALDAV:calendar-user-address-set. Each href must be an absolute
					// URI per RFC 5545 §3.3.3 (CAL-ADDRESS). (SCHEDULE-AGENT is an
					// iCalendar parameter, not a WebDAV property.)
					if t.Feats.CurrentPrincipal == "" {
						return nil
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(t.Feats.CurrentPrincipal, "/"), "0", false, `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					var hrefs []string
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if strings.Contains(ps.Status, "200") {
								hrefs = append(hrefs, ps.Prop.CalendarUserAddressSet.Hrefs...)
							}
						}
					}
					if len(hrefs) == 0 {
						t.Errorf("principal has scheduling collections but no calendar-user-address-set")
						return nil
					}
					for _, href := range hrefs {
						if !strictValidCalAddressURI(href) {
							t.Errorf("calendar-user-address-set href %q is not an absolute URI (RFC 5545 §3.3.3 CAL-ADDRESS)", href)
						}
					}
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
					if err := skipGeneralOutboxProfile(resp); err != nil {
						return err
					}
					expectSchedulingSuccess(t, "scheduling POST", resp.Status)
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
					strictNoteStatus(t, "malformed scheduling message", resp)
					scheduling := resp.Status == 400 && strictErrorPrecondition(resp.Body, caldavNamespace, "valid-scheduling-message")
					calendar := (resp.Status == 403 || resp.Status == 409) && strictErrorPrecondition(resp.Body, caldavNamespace, "valid-calendar-data")
					if !scheduling && !calendar {
						t.Errorf("malformed scheduling message: status %d, want 400 with CALDAV:valid-scheduling-message or 403/409 with CALDAV:valid-calendar-data", resp.Status)
					}
					return nil
				},
			},
			{
				ID: "6.5-post-text-plain-to-outbox", Group: "scheduling", Kind: harness.Negative,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-5\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, map[string]string{"Content-Type": "text/plain"})
					if err != nil {
						return err
					}
					strictExpectErrorIn(t, "free-busy POST with unsupported media type", resp, caldavNamespace, "supported-calendar-data", 403, 409)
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
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.FreeBusyQueryBody("20260202T000000Z", "20260203T000000Z"), map[string]string{"Depth": "1"})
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
					if err := skipGeneralOutboxNegativeProfile(resp); err != nil {
						return err
					}
					strictExpectError(t, "invalid iTIP method/component combination", resp, 400, caldavNamespace, "valid-scheduling-message")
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
					ps := strictPropstat(r, caldavNamespace, "schedule-calendar-transp", 200)
					if ps == nil {
						return nil
					}
					v := strings.ToLower(ps.Prop.InnerXML)
					if !strings.Contains(v, "opaque") && !strings.Contains(v, "transparent") {
						t.Errorf("schedule-calendar-transp not opaque/transparent: %.120s", ps.Prop.InnerXML)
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
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-9\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{OTHER}\r\nATTENDEE:{SELF}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, nil)
					if err != nil {
						return err
					}
					strictExpectError(t, "scheduling message with non-owner ORGANIZER", resp, 403, caldavNamespace, "valid-organizer")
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
						if err := skipGeneralOutboxProfile(resp); err != nil {
							return err
						}
						expectSchedulingSuccess(t, "scheduling POST "+m.method, resp.Status)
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
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:COUNTER\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-13\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{OTHER}\r\nATTENDEE:{SELF}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nFREEBUSY:20260202T090000Z/20260202T100000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
					})
					if err != nil {
						return err
					}
					if err := skipGeneralOutboxNegativeProfile(resp); err != nil {
						return err
					}
					strictExpectError(t, "COUNTER with VFREEBUSY method/component mismatch", resp, 400, caldavNamespace, "valid-scheduling-message")
					return nil
				},
			},
			{
				ID: "6.14-vfreebusy-to-outbox", Group: "scheduling", Kind: harness.Positive,
				RequiresFunc: outboxRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 5546 §3.3.1: a free/busy request is METHOD:REQUEST with a VFREEBUSY.
					body := []byte("BEGIN:VCALENDAR\r\nMETHOD:REQUEST\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-14\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{SELF}\r\nATTENDEE:{OTHER}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, nil)
					if err != nil {
						return err
					}
					strictExpectScheduleResponse(t, "free-busy POST with valid and unknown recipients", resp, map[string]bool{
						t.Feats.CalendarUserAddresses[0]:              true,
						"mailto:caldavtest-recipient@example.invalid": false,
					})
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
					body := []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//t//EN\r\nBEGIN:VFREEBUSY\r\nUID:itip-6-18\r\nDTSTAMP:20260101T000000Z\r\nORGANIZER:{SELF}\r\nATTENDEE:{OTHER}\r\nDTSTART:20260202T000000Z\r\nDTEND:20260203T000000Z\r\nEND:VFREEBUSY\r\nEND:VCALENDAR\r\n")
					resp, err := schedPost(ctx, t, outbox(t), body, map[string]string{
						"Content-Type": "text/calendar; charset=utf-8",
					})
					if err != nil {
						return err
					}
					strictExpectError(t, "scheduling message without METHOD", resp, 400, caldavNamespace, "valid-scheduling-message")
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
					propertyTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					strictScheduleTagHeader(t, "PUT scheduling object", resp, propertyTag)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "GET scheduling object", get, 200)
					strictScheduleTagHeader(t, "GET scheduling object", get, propertyTag)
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
					oldPropertyTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					oldTag := strictScheduleTagHeader(t, "initial scheduling PUT", resp, oldPropertyTag)
					if oldTag == "" {
						return nil
					}
					changed := []byte(strings.Replace(string(schedObj(t, "stag-6-22")), "SUMMARY:iTIP request", "SUMMARY:direct client change", 1))
					resp2, err := t.Fixtures.Request(ctx, "PUT", obj, changed, map[string]string{
						"Content-Type":          "text/calendar; charset=utf-8",
						"If-Schedule-Tag-Match": resp.Headers.Get("Schedule-Tag"),
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "PUT with matching Schedule-Tag", resp2, 200, 204)
					newPropertyTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					newTag := strictScheduleTagHeader(t, "direct scheduling PUT", resp2, newPropertyTag)
					if newTag != "" && newTag == oldTag {
						t.Errorf("direct PUT did not change the organizer's schedule-tag")
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "GET after direct scheduling PUT", get, 200)
					strictScheduleTagHeader(t, "GET after direct scheduling PUT", get, newPropertyTag)
					return nil
				},
			},
			{
				ID: "6.23-put-stale-schedule-tag-412", Group: "scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-23", "VEVENT")
					cal2 := mkCal(ctx, t, "cal-6-23-b", "VEVENT")
					obj := cal + "/sched.ics"
					original := schedObj(t, "stag-6-23")
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, original, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					originalTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					sourceBefore, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "source before stale requests", sourceBefore, 200)
					stale := `"stale-tag-0000"`
					resp2, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-23"), map[string]string{
						"Content-Type":          "text/calendar; charset=utf-8",
						"If-Schedule-Tag-Match": stale,
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "PUT with stale Schedule-Tag", resp2, 412)
					for _, method := range []string{"DELETE", "COPY", "MOVE"} {
						destination := cal2 + "/" + strings.ToLower(method) + ".ics"
						headers := map[string]string{"If-Schedule-Tag-Match": stale}
						if method != "DELETE" {
							headers["Destination"] = t.Client.Root() + "/" + destination
						}
						resp2, err = t.Fixtures.Request(ctx, method, obj, nil, headers)
						if err != nil {
							return err
						}
						strictExpectStatus(t, method+" with stale Schedule-Tag", resp2, 412)
						if method != "DELETE" {
							get, err := t.Fixtures.GET(ctx, destination)
							if err != nil {
								return err
							}
							t.ExpectStatus(get.Status, 404)
						}
						get, err := t.Fixtures.GET(ctx, obj)
						if err != nil {
							return err
						}
						strictExpectStatus(t, "source after stale "+method, get, 200)
						if !ical.EqualUnordered(get.Body, sourceBefore.Body) {
							t.Errorf("stale %s changed the source scheduling object", method)
						}
					}
					currentTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					if currentTag != originalTag {
						t.Errorf("stale requests changed schedule-tag from %q to %q", originalTag, currentTag)
					}
					return nil
				},
			},
			{
				ID: "6.24-proppatch-schedule-tag-protected", Group: "scheduling", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-24", "VEVENT")
					obj := cal + "/sched.ics"
					put, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-24"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "scheduling PUT before protected schedule-tag PROPPATCH", put, 200, 201, 204)
					originalTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					// RFC 6638 §9.3: schedule-tag is a protected property
					body := dav.PropPatchSetBody(`<C:schedule-tag xmlns:C="urn:ietf:params:xml:ns:caldav">"forged"</C:schedule-tag>`)
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", obj, body, nil)
					if err != nil {
						return err
					}
					r := strictProtectedPropupdateResponse(t, "protected schedule-tag PROPPATCH", obj, resp)
					if r != nil {
						strictExpectNo200Propstats(t, "protected schedule-tag PROPPATCH", r)
						strictExpectFailedPropstat(t, "protected schedule-tag", r, caldavNamespace, "schedule-tag", 403)
					}
					strictNoteXMLElement(t, "protected schedule-tag PROPPATCH", resp.Body, davNamespace, "cannot-modify-protected-property")
					currentTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					if currentTag != originalTag {
						t.Errorf("protected PROPPATCH changed schedule-tag from %q to %q", originalTag, currentTag)
					}
					allprop, _, err := t.Fixtures.Propfind(ctx, obj, "0", true)
					if err != nil {
						return err
					}
					allR := strictResponse(t, allprop, obj, "schedule-tag allprop")
					if strictPropstat(allR, caldavNamespace, "schedule-tag", 200) != nil {
						t.Notef("SHOULD: allprop included protected schedule-tag")
					}
					return nil
				},
			},
			{
				ID: "6.25-delete-if-schedule-tag-match", Group: "scheduling", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && schedulingRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-6-25", "VEVENT")
					cal2 := mkCal(ctx, t, "cal-6-25-b", "VEVENT")
					obj := cal + "/sched.ics"
					resp, err := t.Fixtures.Request(ctx, "PUT", obj, schedObj(t, "stag-6-25"), map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "initial scheduling PUT", resp, 200, 201, 204)
					originalTag, err := scheduleTagProperty(ctx, t, obj)
					if err != nil {
						return err
					}
					tag := strictScheduleTagHeader(t, "initial scheduling PUT", resp, originalTag)
					if tag == "" {
						return nil
					}
					copyPath := cal2 + "/copy.ics"
					copyResp, err := t.Fixtures.Request(ctx, "COPY", obj, nil, map[string]string{"Destination": t.Client.Root() + "/" + copyPath})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "COPY scheduling object", copyResp, 201, 204)
					t.Fixtures.Track(copyPath)
					copyTag, err := scheduleTagProperty(ctx, t, copyPath)
					if err != nil {
						return err
					}
					copyHeaderTag := strictScheduleTagHeader(t, "COPY scheduling object", copyResp, copyTag)
					if copyHeaderTag != "" && copyTag == originalTag {
						t.Errorf("direct COPY did not change the organizer's schedule-tag")
					}
					movePath := cal2 + "/moved.ics"
					moveResp, err := t.Fixtures.Request(ctx, "MOVE", copyPath, nil, map[string]string{"Destination": t.Client.Root() + "/" + movePath})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "MOVE scheduling object", moveResp, 201, 204)
					t.Fixtures.Track(movePath)
					moveTag, err := scheduleTagProperty(ctx, t, movePath)
					if err != nil {
						return err
					}
					moveHeaderTag := strictScheduleTagHeader(t, "MOVE scheduling object", moveResp, moveTag)
					if moveHeaderTag != "" && moveTag == copyTag {
						t.Errorf("direct MOVE did not change the organizer's schedule-tag")
					}
					del, err := t.Fixtures.Request(ctx, "DELETE", obj, nil, map[string]string{"If-Schedule-Tag-Match": resp.Headers.Get("Schedule-Tag")})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "DELETE with matching Schedule-Tag", del, 200, 204)
					t.Fixtures.Track(obj)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					return nil
				},
			},
		},
	})
}
