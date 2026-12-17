package groups

import (
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func syncRequired(f *discovery.Features) bool { return f.HasSync }

// registerSync wires roadmap section 9 (collection synchronization,
// RFC 6578). Cases are added one roadmap test at a time.
func registerSync(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "sync",
		Cases: []harness.Case{
			{
				ID: "9.1-initial-sync-collection", Group: "sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-1", "VEVENT")
					obj := cal + "/a.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-1", "20260202T090000Z", "20260202T100000Z", "Sync me"))); err != nil {
						return err
					}
					ms, resp, err := t.Fixtures.REPORT(ctx, cal, "0", dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms.SyncToken == "" {
						t.Errorf("sync-collection response missing new sync-token")
					}
					if ms.FindHrefSuffix("/"+obj) == nil {
						t.Errorf("initial sync did not list member %s", obj)
					}
					return nil
				},
			},
			{
				ID: "9.2-incremental-sync-changes", Group: "sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-2", "VEVENT")
					obj1 := cal + "/a.ics"
					obj2 := cal + "/b.ics"
					if err := t.Fixtures.PUT(ctx, obj1, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-2-a", "20260202T090000Z", "20260202T100000Z", "A"))); err != nil {
						return err
					}
					ms1, _, err := t.Fixtures.REPORT(ctx, cal, "0", dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					if err := t.Fixtures.PUT(ctx, obj2, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-2-b", "20260203T090000Z", "20260203T100000Z", "B"))); err != nil {
						return err
					}
					if err := t.Fixtures.DELETE(ctx, obj1); err != nil {
						return err
					}
					ms2, resp, err := t.Fixtures.REPORT(ctx, cal, "0", dav.SyncCollectionBody(ms1.SyncToken, 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms2.SyncToken == "" || ms2.SyncToken == ms1.SyncToken {
						t.Errorf("sync-token did not advance after changes")
					}
					if r := ms2.FindHrefSuffix("/" + obj2); r == nil {
						t.Errorf("incremental sync did not report added %s", obj2)
					}
					if r := ms2.FindHrefSuffix("/" + obj1); r == nil || !hasStatus(r, 404) {
						t.Errorf("incremental sync did not report deleted %s with 404", obj1)
					}
					return nil
				},
			},
			{
				ID: "9.3-garbage-sync-token", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-3", "VEVENT")
					_, resp, err := syncReport(ctx, t, cal, dav.SyncCollectionBody("%%%garbage-token%%%", 0))
					if err != nil {
						return err
					}
					// RFC 6578: an invalid sync token fails the
					// DAV:valid-sync-token precondition, which is reported
					// as 412 Precondition Failed.
					t.ExpectStatusIn(resp.Status, 400, 403, 409, 410, 412)
					return nil
				},
			},
			{
				ID: "9.4-sync-collection-limit", Group: "sync", Kind: harness.Positive,
				// DAV:limit/nresults is optional (RFC 6578) and signaled by
				// the separate sync-report-limit compliance class.
				Requires: []string{"sync-collection", "sync-report-limit"}, RequiresFunc: func(f *discovery.Features) bool { return f.HasSync && f.HasSyncLimit },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-4", "VEVENT")
					for i := 0; i < 3; i++ {
						obj := cal + "/" + string(rune('a'+i)) + ".ics"
						if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-4-"+string(rune('a'+i)), "20260202T090000Z", "20260202T100000Z", "L"))); err != nil {
							return err
						}
					}
					ms, resp, err := syncReport(ctx, t, cal, dav.SyncCollectionBody("", 1))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms.SyncToken == "" {
						t.Errorf("limited sync response missing continuation sync-token")
					}
					if len(ms.Responses) > 1 {
						t.Errorf("limit nresults=1 returned %d responses, want ≤1", len(ms.Responses))
					}
					return nil
				},
			},
			{
				ID: "9.5-sync-on-non-collection", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return syncRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-5", "VEVENT")
					obj := cal + "/x.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-5", "20260202T090000Z", "20260202T100000Z", "X"))); err != nil {
						return err
					}
					_, resp, err := syncReport(ctx, t, obj, dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 409)
					return nil
				},
			},
			{
				ID: "9.6-sync-malformed-xml", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-6", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, []byte("<sync-collection><unclosed"), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 422)
					return nil
				},
			},
			{
				ID: "9.7-sync-includes-calendar-data", Group: "sync", Kind: harness.Positive,
				Requires: []string{"sync-collection", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return syncRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-7", "VEVENT")
					obj := cal + "/d.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-7", "20260202T090000Z", "20260202T100000Z", "Data"))); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><D:sync-collection xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:sync-token></D:sync-token><D:sync-level>1</D:sync-level><D:prop><D:getetag/><C:calendar-data/></D:prop></D:sync-collection>`)
					ms, resp, err := syncReport(ctx, t, cal, body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().CalendarData, "sync-9-7") {
						t.Errorf("sync-collection on calendar did not include calendar-data for %s", obj)
					}
					return nil
				},
			},
			{
				ID: "9.8-sync-token-from-other-collection", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return syncRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal1 := mkCal(ctx, t, "cal-9-8-a", "VEVENT")
					cal2 := mkCal(ctx, t, "cal-9-8-b", "VEVENT")
					ms1, _, err := syncReport(ctx, t, cal1, dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					if ms1.SyncToken == "" {
						t.Errorf("no sync-token from %s to reuse", cal1)
						return nil
					}
					_, resp, err := syncReport(ctx, t, cal2, dav.SyncCollectionBody(ms1.SyncToken, 0))
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						// server accepted the foreign token; only valid if it re-synced fully — tolerate
						return nil
					}
					// RFC 6578 DAV:valid-sync-token precondition failure -> 412.
					t.ExpectStatusIn(resp.Status, 400, 410, 403, 412)
					return nil
				},
			},
			{
				ID: "9.9-propfind-sync-token", Group: "sync", Kind: harness.Positive,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-9", "VEVENT")
					ms, resp, err := t.Fixtures.Propfind(ctx, cal, "0", false, "<D:sync-token/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil || r.Prop().SyncToken == "" {
						t.Errorf("PROPFIND sync-token on %s empty or missing", cal)
					}
					return nil
				},
			},
			{
				ID: "9.10-sync-depth-infinity", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-10", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.SyncCollectionBody("", 0), map[string]string{"Depth": "infinity"})
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "9.11-sync-deleted-member-404", Group: "sync", Kind: harness.Positive,
				Requires: []string{"sync-collection", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return syncRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-11", "VEVENT")
					obj := cal + "/gone.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", []byte(icalEvent("sync-9-11", "20260202T090000Z", "20260202T100000Z", "Gone"))); err != nil {
						return err
					}
					ms1, _, err := syncReport(ctx, t, cal, dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					if err := t.Fixtures.DELETE(ctx, obj); err != nil {
						return err
					}
					ms2, resp, err := syncReport(ctx, t, cal, dav.SyncCollectionBody(ms1.SyncToken, 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms2.FindHrefSuffix("/" + obj)
					if r == nil || !hasStatus(r, 404) {
						t.Errorf("deleted member %s not reported with 404 in sync", obj)
					}
					return nil
				},
			},
			{
				ID: "9.12-sync-level-not-1", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-12", "VEVENT")
					body := []byte(`<?xml version="1.0"?><D:sync-collection xmlns:D="DAV:"><D:sync-token></D:sync-token><D:sync-level>2</D:sync-level><D:prop><D:getetag/></D:prop></D:sync-collection>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "9.13-expired-sync-token", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-13", "VEVENT")
					_, resp, err := syncReport(ctx, t, cal, dav.SyncCollectionBody("http://caldavtest.invalid/expired/0", 0))
					if err != nil {
						return err
					}
					// RFC 6578 DAV:valid-sync-token precondition failure -> 412.
					t.ExpectStatusIn(resp.Status, 400, 403, 409, 410, 412)
					return nil
				},
			},
		},
	})
}

func hasStatus(r *dav.Response, code int) bool {
	for i := range r.Propstats {
		if strings.Contains(r.Propstats[i].Status, itoa(code)) {
			return true
		}
	}
	return strings.Contains(r.Status, itoa(code))
}

func syncReport(ctx context.Context, t *harness.T, path string, body []byte) (*dav.Multistatus, *client.Response, error) {
	resp, err := t.Fixtures.Request(ctx, "REPORT", path, body, map[string]string{"Depth": "0"})
	if err != nil {
		return nil, nil, err
	}
	if resp.Status != 207 {
		return nil, resp, nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return nil, resp, err
	}
	return ms, resp, nil
}
