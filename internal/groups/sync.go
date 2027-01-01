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
					strictSyncResponseShapes(t, "initial sync response shapes", resp.Body, false)
					if ms == nil {
						return nil
					}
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
					ms1, resp1, err := t.Fixtures.REPORT(ctx, cal, "0", dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					if ms1 == nil {
						t.ExpectMultistatus(resp1)
						return nil
					}
					t.ExpectMultistatus(resp1)
					strictSyncResponseShapes(t, "initial incremental sync response shapes", resp1.Body, false)
					if ms1.SyncToken == "" {
						t.Errorf("initial sync response missing sync-token")
						return nil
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
					strictSyncResponseShapes(t, "incremental sync response shapes", resp.Body, false)
					if ms2 == nil {
						return nil
					}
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
					strictExpectError(t, "garbage sync token", resp, 0, davNamespace, "valid-sync-token")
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
					token := ""
					seen := map[string]bool{}
					requestHref := strictHrefPath("/" + cal)
					for page := 0; page < 10; page++ {
						ms, resp, err := syncReport(ctx, t, cal, dav.SyncCollectionBody(token, 1))
						if err != nil {
							return err
						}
						if resp.Status != 207 {
							strictExpectError(t, "sync limit the server cannot honor", resp, 0, davNamespace, "number-of-matches-within-limits")
							t.Notef("server cannot truncate the sync result to nresults=1")
							return nil
						}
						t.ExpectMultistatus(resp)
						if ms == nil {
							return nil
						}
						if ms.SyncToken == "" {
							t.Errorf("limited sync page %d missing sync-token", page)
							return nil
						}
						strictSyncResponseShapes(t, "truncated sync response", resp.Body, true)
						truncated := false
						members := 0
						for i := range ms.Responses {
							r := &ms.Responses[i]
							code, statusErr := dav.StatusCode(r.Status)
							if statusErr == nil && code == 507 {
								if strictHrefPath(r.Href) != requestHref {
									t.Errorf("sync truncation 507 is on %q instead of the request-URI", r.Href)
									continue
								}
								truncated = true
								root, xmlErr := strictParseXML(resp.Body)
								if xmlErr == nil && strictXMLDescendant(root, davNamespace, "number-of-matches-within-limits") == nil {
									t.Notef("SHOULD: sync truncation omitted DAV:number-of-matches-within-limits")
								}
								continue
							}
							href := strictHrefPath(r.Href)
							members++
							if seen[href] {
								t.Errorf("sync continuation returned duplicate href %q", r.Href)
							}
							seen[href] = true
						}
						if members > 1 {
							t.Errorf("sync limit nresults=1 returned %d member responses, excluding the 507", members)
						}
						if !truncated {
							for i := 0; i < 3; i++ {
								href := strictHrefPath("/" + cal + "/" + string(rune('a'+i)) + ".ics")
								if !seen[href] {
									t.Errorf("sync continuation walk missing %s", href)
								}
							}
							if len(seen) != 3 {
								t.Errorf("sync continuation walk returned %d unique members, want 3", len(seen))
							}
							return nil
						}
						if ms.SyncToken == token {
							t.Errorf("truncated sync page %d repeated its partial sync-token", page)
							return nil
						}
						token = ms.SyncToken
					}
					t.Errorf("sync continuation did not complete within 10 pages")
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
					body := []byte(`<?xml version="1.0"?><D:sync-collection xmlns:D="DAV:"><D:sync-token></D:sync-token><D:sync-level>1</D:sync-level><D:prop><D:getetag/><D:getcontenttype/></D:prop></D:sync-collection>`)
					ms, resp, err := syncReport(ctx, t, cal, body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					strictSyncResponseShapes(t, "calendar-data sync response shapes", resp.Body, false)
					if ms == nil {
						return nil
					}
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || r.Prop() == nil || strings.TrimSpace(r.Prop().Getetag) == "" {
						t.Errorf("sync-collection on calendar did not include the requested DAV:getetag for %s", obj)
					}
					if r == nil || r.Prop() == nil || !strings.Contains(strings.ToLower(r.Prop().Getcontenttype), "text/calendar") {
						t.Errorf("sync-collection on calendar did not include the requested DAV:getcontenttype for %s", obj)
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
					ms1, resp1, err := syncReport(ctx, t, cal1, dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					if ms1 == nil {
						t.ExpectMultistatus(resp1)
						return nil
					}
					t.ExpectMultistatus(resp1)
					strictSyncResponseShapes(t, "foreign-token initial sync response shapes", resp1.Body, false)
					if ms1.SyncToken == "" {
						t.Errorf("no sync-token from %s to reuse", cal1)
						return nil
					}
					_, resp, err := syncReport(ctx, t, cal2, dav.SyncCollectionBody(ms1.SyncToken, 0))
					if err != nil {
						return err
					}
					strictExpectError(t, "sync token from another collection", resp, 0, davNamespace, "valid-sync-token")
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
					if ms == nil {
						return nil
					}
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
					for _, depth := range []string{"1", "infinity"} {
						resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.SyncCollectionBody("", 0), map[string]string{"Depth": depth})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "sync-collection with nonzero HTTP Depth", resp, 400)
					}
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, dav.SyncCollectionBody("", 0), nil)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					strictSyncResponseShapes(t, "default-depth sync response shapes", resp.Body, false)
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
					ms1, resp1, err := syncReport(ctx, t, cal, dav.SyncCollectionBody("", 0))
					if err != nil {
						return err
					}
					if ms1 == nil {
						t.ExpectMultistatus(resp1)
						return nil
					}
					t.ExpectMultistatus(resp1)
					strictSyncResponseShapes(t, "initial deleted-member sync response shapes", resp1.Body, false)
					if ms1.SyncToken == "" {
						t.Errorf("initial sync response missing sync-token")
						return nil
					}
					if err := t.Fixtures.DELETE(ctx, obj); err != nil {
						return err
					}
					ms2, resp, err := syncReport(ctx, t, cal, dav.SyncCollectionBody(ms1.SyncToken, 0))
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					strictSyncResponseShapes(t, "deleted-member sync response shape", resp.Body, false)
					if ms2 == nil {
						return nil
					}
					r := ms2.FindHrefSuffix("/" + obj)
					if r == nil || !hasStatus(r, 404) {
						t.Errorf("deleted member %s not reported with 404 in sync", obj)
					}
					return nil
				},
			},
			{
				ID: "9.12-sync-level-invalid", Group: "sync", Kind: harness.Negative,
				Requires: []string{"sync-collection"}, RequiresFunc: syncRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-9-12", "VEVENT")
					for _, level := range []string{"2", "0", "banana", ""} {
						body := []byte(`<?xml version="1.0"?><D:sync-collection xmlns:D="DAV:"><D:sync-token></D:sync-token><D:sync-level>` + level + `</D:sync-level><D:prop><D:getetag/></D:prop></D:sync-collection>`)
						resp, err := t.Fixtures.Request(ctx, "REPORT", cal, body, map[string]string{"Depth": "0"})
						if err != nil {
							return err
						}
						strictNon2xx(t, "sync-collection with invalid sync-level "+level, resp)
					}
					valid := []byte(`<?xml version="1.0"?><D:sync-collection xmlns:D="DAV:"><D:sync-token></D:sync-token><D:sync-level>infinite</D:sync-level><D:prop><D:getetag/></D:prop></D:sync-collection>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", cal, valid, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					strictSyncResponseShapes(t, "infinite sync-level response shapes", resp.Body, false)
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
					strictExpectError(t, "expired sync token", resp, 0, davNamespace, "valid-sync-token")
					return nil
				},
			},
		},
	})
}

func hasStatus(r *dav.Response, code int) bool {
	for i := range r.Propstats {
		if status, err := dav.StatusCode(r.Propstats[i].Status); err == nil && status == code {
			return true
		}
	}
	status, err := dav.StatusCode(r.Status)
	return err == nil && status == code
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
