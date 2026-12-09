package groups

import (
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func proxyRequired(f *discovery.Features) bool { return f.HasCalendarProxy && f.HasSecondUser }

// registerProxy wires roadmap section 7 (calendar proxy, RFC 6638 §3-4).
// Cases are added one roadmap test at a time.
func registerProxy(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "proxy",
		Cases: []harness.Case{
			{
				ID: "7.1-proxy-properties-on-principal", Group: "proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false,
						`<C:calendar-proxy-read xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
						`<C:calendar-proxy-write xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + p)
					}
					if r == nil || r.Prop() == nil {
						t.Errorf("principal %s not in PROPFIND response", p)
					}
					return nil
				},
			},
			{
				ID: "7.2-proxy-read-calendar-query", Group: "proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return proxyRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-7-2", "VEVENT")
					if err := t.Fixtures.PUT(ctx, cal+"/e.ics", "text/calendar; charset=utf-8", []byte(icalEvent("proxy-7-2", "20260202T090000Z", "20260202T100000Z", "P"))); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					body := []byte(`<?xml version="1.0"?><C:propertyupdate xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:set><D:prop><C:calendar-proxy-read><D:href>` + pb + `</D:href></C:calendar-proxy-read></D:prop></D:set></C:propertyupdate>`)
					if resp, err := t.Fixtures.Request(ctx, "PROPPATCH", p, body, nil); err != nil {
						return err
					} else if resp.Status != 207 {
						return nil
					}
					q := []byte(`<?xml version="1.0"?><C:calendar-query xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:prop><D:getetag/></D:prop><C:filter><C:comp-filter name="VCALENDAR"><C:comp-filter name="VEVENT"/></C:comp-filter></C:filter></C:calendar-query>`)
					bResp, err := t.Client2.Do(ctx, client.Request{Method: "REPORT", Path: cal, Body: q, Headers: map[string]string{"Depth": "1"}})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(bResp.Status, 207, 200)
					if bResp.Status == 207 && !strings.Contains(string(bResp.Body), "proxy-7-2") {
						t.Errorf("proxy calendar-query did not return the event")
					}
					return nil
				},
			},
			{
				ID: "7.3-non-proxy-write-denied", Group: "proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return proxyRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-7-3", "VEVENT")
					bPut, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: cal + "/evil.ics", Body: []byte(icalEvent("evil-7-3", "20260202T090000Z", "20260202T100000Z", "E")),
						Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"}})
					if err != nil {
						return err
					}
					if bPut.Status >= 200 && bPut.Status < 300 {
						t.Fixtures.Track(cal + "/evil.ics")
						t.Errorf("non-proxy user B wrote to user A's calendar")
					}
					t.ExpectStatusIn(bPut.Status, 403, 401, 404)
					return nil
				},
			},
			{
				ID: "7.4-proxy-props-on-non-principal", Group: "proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-7-4")
					ms, resp, err := t.Fixtures.Propfind(ctx, col, "0", false,
						`<C:calendar-proxy-read xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
						`<C:calendar-proxy-write xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						r := ms.FindHrefSuffix("/" + col)
						if r == nil {
							return nil
						}
						for i := range r.Propstats {
							if strings.Contains(r.Propstats[i].Status, "404") {
								return nil
							}
						}
						if r.Prop() != nil && (strings.Contains(r.Prop().InnerXML, "calendar-proxy-read") || strings.Contains(r.Prop().InnerXML, "calendar-proxy-write")) {
							t.Errorf("calendar-proxy properties present on non-principal collection")
						}
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 404)
					return nil
				},
			},
		},
	})
}
