package groups

import (
	"context"
	"encoding/json"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/testdata"
)

func jcalRequired(f *discovery.Features) bool { return calRequired(f) && f.SupportsJCal }
func xcardRequired(f *discovery.Features) bool {
	return abRequired(f) && f.SupportsXCard
}

// registerNegotiation wires roadmap section 15 (content-negotiation data
// formats). Cases are added one roadmap test at a time.
func registerNegotiation(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "negotiation",
		Cases: []harness.Case{
			{
				ID: "15.1-jcal-get", Group: "negotiation", Kind: harness.Positive,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-15-1", "VEVENT")
					obj := cal + "/j.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: obj,
						Headers: map[string]string{"Accept": "application/calendar+json"}})
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 207 {
						t.ExpectStatusIn(resp.Status, 200, 207)
						return nil
					}
					if ct := resp.Headers.Get("Content-Type"); !strings.Contains(ct, "calendar+json") {
						t.Errorf("Content-Type %q, want application/calendar+json", ct)
					}
					var arr []any
					if err := json.Unmarshal(resp.Body, &arr); err != nil || len(arr) == 0 || arr[0] != "vcalendar" {
						t.Errorf("jCal body is not a vcalendar array: %.80s", resp.Body)
					}
					return nil
				},
			},
			{
				ID: "15.2-jcal-roundtrip", Group: "negotiation", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: jcalRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-15-2", "VEVENT")
					obj := cal + "/r.ics"
					src := testdata.MustGet("ical/valid/event.ics")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", src); err != nil {
						return err
					}
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: obj,
						Headers: map[string]string{"Accept": "application/calendar+json"}})
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 207 {
						t.ExpectStatusIn(resp.Status, 200, 207)
						return nil
					}
					var arr []any
					if err := json.Unmarshal(resp.Body, &arr); err != nil {
						t.Errorf("jCal body not valid JSON: %v", err)
						return nil
					}
					props := jcalProps(arr)
					uid, ok := props["uid"]
					if !ok || !strings.Contains(string(src), "UID:"+uid) {
						t.Errorf("jCal UID %q does not match source iCalendar", uid)
					}
					summary, ok := props["summary"]
					if !ok || !strings.Contains(string(src), "SUMMARY:"+summary) {
						t.Errorf("jCal SUMMARY %q does not match source iCalendar", summary)
					}
					return nil
				},
			},
			{
				ID: "15.3-xcard-get", Group: "negotiation", Kind: harness.Positive,
				Requires: []string{"addressbook"}, RequiresFunc: xcardRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					ab := mkAB(ctx, t, "ab-15-3")
					obj := ab + "/x.vcf"
					if err := t.Fixtures.PUT(ctx, obj, "text/vcard; charset=utf-8", testdata.MustGet("vcard/valid/vcard30-alice.vcf")); err != nil {
						return err
					}
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: obj,
						Headers: map[string]string{"Accept": "application/vcard+xml"}})
					if err != nil {
						return err
					}
					if resp.Status != 200 {
						t.ExpectStatus(resp.Status, 200)
						return nil
					}
					if !strings.Contains(string(resp.Body), "vcard") {
						t.Errorf("xCard response not well-formed vCard XML: %.80s", resp.Body)
					}
					return nil
				},
			},
			{
				ID: "15.4-accept-unsupported-media-type", Group: "negotiation", Kind: harness.Negative,
				Requires: []string{"calendar-access"}, RequiresFunc: calRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-15-4", "VEVENT")
					obj := cal + "/n.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", testdata.MustGet("ical/valid/event.ics")); err != nil {
						return err
					}
					resp, err := t.Client.Do(ctx, client.Request{Method: "GET", Path: obj,
						Headers: map[string]string{"Accept": "application/x-nonsense-9"}})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 406, 200, 207)
					return nil
				},
			},
			{
				ID: "15.5-put-jcal-unsupported", Group: "negotiation", Kind: harness.Negative,
				Requires:     []string{"calendar-access"},
				RequiresFunc: func(f *discovery.Features) bool { return calRequired(f) && !f.SupportsJCal },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-15-5", "VEVENT")
					jcal := `["vcalendar",[],[["uid",{},"text","jcal-15-5"],["dtstamp",{},"date-time","20260101T000000Z"],["prodid",{},"text","-//t//t//EN"],["version",{},"text","2.0"]],[["vevent",[["uid",{},"text","jcal-15-5"],["dtstamp",{},"date-time","20260101T000000Z"],["dtstart",{},"date-time","20260202T090000Z"]],[]]]]`
					resp, err := t.Fixtures.Request(ctx, "PUT", cal+"/j.json", []byte(jcal),
						map[string]string{"Content-Type": "application/calendar+json"})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(cal + "/j.json")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 415, 400, 403)
					return nil
				},
			},
		},
	})
}

// jcalProps flattens a jCal component tree into a lowercase prop-name →
// value map (values of type text only).
func jcalProps(comp []any) map[string]string {
	out := map[string]string{}
	var walk func(c []any)
	walk = func(c []any) {
		if len(c) < 3 {
			return
		}
		props, ok := c[2].([]any)
		if !ok {
			return
		}
		for _, p := range props {
			pa, ok := p.([]any)
			if !ok || len(pa) < 4 {
				continue
			}
			name, _ := pa[0].(string)
			val, _ := pa[3].(string)
			out[strings.ToLower(name)] = val
		}
		comps, _ := c[3].([]any)
		for _, sub := range comps {
			if sa, ok := sub.([]any); ok {
				walk(sa)
			}
		}
	}
	walk(comp)
	return out
}
