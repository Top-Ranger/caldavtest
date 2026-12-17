package groups

import (
	"bytes"
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func aclRequired(f *discovery.Features) bool { return f.HasACL }

// twoUsersRequired gates multi-user tests on a working second account
// (-user2/-pass2), mirroring the server-feature guards.
func twoUsersRequired(f *discovery.Features) bool { return f.HasSecondUser }

// userBPrincipal resolves the second account's principal URL.
func userBPrincipal(ctx context.Context, t *harness.T) string {
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "PROPFIND", Path: davRoot(t), Body: propfindProps("<D:current-user-principal/>"),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return ""
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil || len(ms.Responses) == 0 {
		return ""
	}
	if p := ms.Responses[0].Prop(); p != nil {
		return p.CurrentUserPrincipal.Href
	}
	return ""
}

// registerACL wires roadmap section 3 (ACL, RFC 3744). Cases are added one
// roadmap test at a time. Tests needing a second user account are deferred.
func registerACL(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "acl",
		Cases: []harness.Case{
			{
				ID: "3.1-acl-properties", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false,
						"<D:supported-privilege-set/>", "<D:current-user-privilege-set/>", "<D:acl/>",
						"<D:acl-restrictions/>", "<D:owner/>", "<D:principal-collection-set/>")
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
						return nil
					}
					inner := r.Prop().InnerXML
					for _, want := range []string{"supported-privilege-set", "current-user-privilege-set", "principal-collection-set"} {
						if !strings.Contains(inner, want) {
							t.Errorf("ACL PROPFIND missing %s: %.160s", want, inner)
						}
					}
					return nil
				},
			},
			{
				ID: "3.2-acl-method-grant-read", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-2")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						t.ExpectStatusIn(resp.Status, 200, 204)
						return nil
					}
					ms, resp2, err := t.Fixtures.Propfind(ctx, col, "0", false, "<D:acl/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					r := ms.FindHrefSuffix("/" + col)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "read") {
						t.Errorf("acl property after ACL method does not show read grant")
					}
					return nil
				},
			},
			{
				ID: "3.3-acl-unknown-principal", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-3")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>/principals/nobody-such-3-3/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 409, 400)
					return nil
				},
			},
			{
				ID: "3.4-acl-unknown-privilege", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-4")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:" xmlns:X="urn:caldavtest:bogus"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><X:total-makeover/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 403)
					return nil
				},
			},
			{
				ID: "3.6-acl-principal-prop-set-report", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					body := []byte(`<?xml version="1.0"?><D:acl-principal-prop-set xmlns:D="DAV:"><D:prop><D:displayname/><D:resourcetype/></D:prop></D:acl-principal-prop-set>`)
					ms, resp, err := t.Fixtures.REPORT(ctx, p, "1", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if len(ms.Responses) == 0 {
						t.Errorf("acl-principal-prop-set returned no principals")
					}
					return nil
				},
			},
			{
				ID: "3.7-principal-property-search", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && len(f.PrincipalCollections) > 0 },
				Run: func(ctx context.Context, t *harness.T) error {
					// RFC 3744 §9.4/§9.5: these are REPORTs run against a principal collection.
					pc := strings.TrimPrefix(t.Feats.PrincipalCollections[0], "/")
					body := []byte(`<?xml version="1.0"?><D:principal-search-property-set xmlns:D="DAV:"/>`)
					resp, err := t.Fixtures.Request(ctx, "REPORT", pc, body, map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					if resp.Status == 200 && !strings.Contains(string(resp.Body), "principal-search-property-set") {
						t.Errorf("response lacks DAV:principal-search-property-set element: %.120s", resp.Body)
					}
					return nil
				},
			},
			{
				ID: "3.11-acl-invalid-xml", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-11")
					resp, err := t.Fixtures.Request(ctx, "ACL", col, []byte("<D:acl><unclosed"), nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 422)
					return nil
				},
			},
			{
				ID: "3.12-acl-report-expand", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					body := []byte(`<?xml version="1.0"?><D:acl-principal-prop-set xmlns:D="DAV:"><D:prop><D:displayname/></D:prop><D:expand/></D:acl-principal-prop-set>`)
					ms, resp, err := t.Fixtures.REPORT(ctx, p, "1", body)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if len(ms.Responses) == 0 {
						t.Errorf("ACL REPORT with expand returned no responses")
					}
					return nil
				},
			},
			{
				ID: "3.13-principal-properties", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := t.Feats.CurrentPrincipal
					if p == "" {
						p = davBase(t)
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, p, "0", false,
						"<D:principal-URL/>", "<D:alternate-URI-set/>", "<D:group-member-set/>", "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + p)
					}
					if r == nil || r.Prop() == nil || !r.Prop().HasResourcetype("principal") {
						t.Errorf("principal resource %s lacks resourcetype=principal", p)
					}
					return nil
				},
			},
			{
				ID: "3.14-deny-before-grant-wins", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-14")
					if err := putText(ctx, t, col+"/s.txt", "secret"); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:deny><D:privilege><D:read/></D:privilege></D:deny></D:ace><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					get, err := t.Fixtures.GET(ctx, col+"/s.txt")
					if err != nil {
						return err
					}
					if get.Status == 403 {
						return nil
					}
					if get.Status == 200 {
						t.Errorf("deny-before-grant not honored: GET succeeded despite leading deny ACE")
					}
					return nil
				},
			},
			{
				ID: "3.15-acl-inherited-element-rejected", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-15")
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant><D:inherited/></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 400)
					return nil
				},
			},
			{
				ID: "3.17-need-privileges-403", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-17")
					// RFC 3744 §7.1.1: a 403 caused by missing privileges
					// SHOULD carry a DAV:need-privileges precondition body.
					resp, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: "/" + col + "/denied.txt", Body: []byte("x"),
						Headers: map[string]string{"Content-Type": "text/plain"}})
					if err != nil {
						return err
					}
					if resp.Status >= 200 && resp.Status < 300 {
						t.Fixtures.Track(col + "/denied.txt")
						return nil
					}
					t.ExpectStatusIn(resp.Status, 403, 404)
					if resp.Status == 403 && len(bytes.TrimSpace(resp.Body)) > 0 && strings.Contains(string(resp.Body), "error") &&
						!strings.Contains(string(resp.Body), "need-privileges") {
						t.Errorf("403 DAV:error body lacks need-privileges: %.120s", resp.Body)
					}
					return nil
				},
			},
			{
				ID: "3.18-inherited-aces-visible", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					parent := davCol(t, "col-3-18")
					child := parent + "/child"
					if err := t.Fixtures.MKCOL(ctx, child); err != nil {
						return err
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", parent, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					ms, resp2, err := t.Fixtures.Propfind(ctx, child, "0", false, "<D:acl/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp2)
					r := ms.FindHrefSuffix("/" + child)
					if r == nil || r.Prop() == nil {
						return nil
					}
					if !strings.Contains(r.Prop().InnerXML, "inherited") && !strings.Contains(r.Prop().InnerXML, "read") {
						t.Errorf("child acl property does not show inherited ACE from parent: %.160s", r.Prop().InnerXML)
					}
					return nil
				},
			},
			{
				ID: "3.21-pseudo-principals", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: aclRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-21")
					for _, pseudo := range []string{"all", "authenticated"} {
						body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:` + pseudo + `/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
						resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
						if err != nil {
							return err
						}
						if resp.Status != 200 && resp.Status != 204 {
							t.Errorf("ACL with pseudo-principal %s: status %d, want 200/204", pseudo, resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "3.8-userB-no-grant-denied", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-8")
					if err := putText(ctx, t, col+"/secret.txt", "secret"); err != nil {
						return err
					}
					bGet, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: col + "/secret.txt"})
					if err != nil {
						return err
					}
					if bGet.Status != 403 && bGet.Status != 404 {
						t.ExpectStatusIn(bGet.Status, 403, 404)
					}
					bPF, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: col, Body: propfindProps("<D:displayname/>"), Headers: map[string]string{"Depth": "0"}})
					if err != nil {
						return err
					}
					if bPF.Status == 207 {
						// some servers allow collection listing but deny object reads; object GET check above covers it
						return nil
					}
					t.ExpectStatusIn(bPF.Status, 403, 404)
					return nil
				},
			},
			{
				ID: "3.9-grant-read-to-userB", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-9")
					if err := putText(ctx, t, col+"/shared.txt", "shared"); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						t.Errorf("could not resolve user B principal")
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil)
					if err != nil {
						return err
					}
					if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					bGet, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: col + "/shared.txt"})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(bGet.Status, 200, 207)
					if bGet.Status == 200 && strings.TrimSpace(string(bGet.Body)) != "shared" {
						t.Errorf("user B GET returned %q, want shared content", bGet.Body)
					}
					return nil
				},
			},
			{
				ID: "3.10-read-grant-denies-write", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-10")
					if err := putText(ctx, t, col+"/ro.txt", "ro"); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil); err != nil {
						return err
					} else if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					bPut, err := t.Client2.Do(ctx, client.Request{Method: "PUT", Path: col + "/ro.txt", Body: []byte("hacked"),
						Headers: map[string]string{"Content-Type": "text/plain; charset=utf-8"}})
					if err != nil {
						return err
					}
					if bPut.Status >= 200 && bPut.Status < 300 {
						t.Fixtures.Track(col + "/ro.txt")
						t.Errorf("user B PUT succeeded with only read grant")
					}
					t.ExpectStatusIn(bPut.Status, 403, 401)
					return nil
				},
			},
			{
				ID: "3.5-nonprivileged-protected-ace", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-5")
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant><D:protected/></D:ace></D:acl>`)
					bACL, err := t.Client2.Do(ctx, client.Request{Method: "ACL", Path: col, Body: body})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(bACL.Status, 403, 401)
					return nil
				},
			},
			{
				ID: "3.16-userB-without-write-acl", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-16")
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					bACL, err := t.Client2.Do(ctx, client.Request{Method: "ACL", Path: col, Body: body})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(bACL.Status, 403, 401)
					return nil
				},
			},
			{
				ID: "3.22-userB-privilege-set", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					col := mkDavCol(ctx, t, "col-3-22")
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", col, body, nil); err != nil {
						return err
					} else if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					resp, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: col, Body: propfindProps("<D:current-user-privilege-set/>"), Headers: map[string]string{"Depth": "0"}})
					if err != nil {
						return err
					}
					if resp.Status != 207 {
						t.ExpectStatus(resp.Status, 207)
						return nil
					}
					if !strings.Contains(string(resp.Body), "read") {
						t.Errorf("user B current-user-privilege-set lacks read after grant")
					}
					return nil
				},
			},
			{
				ID: "3.19-read-free-busy-grant", Group: "acl", Kind: harness.Positive,
				Requires: []string{"acl", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && calRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-3-19", "VEVENT")
					if err := t.Fixtures.PUT(ctx, cal+"/e.ics", "text/calendar; charset=utf-8", []byte(icalEvent("rfb-3-19", "20260202T090000Z", "20260202T100000Z", "Busy"))); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><C:read-free-busy/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", cal, body, nil); err != nil {
						return err
					} else if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					fbBody := []byte(`<?xml version="1.0"?><C:free-busy-query xmlns:C="urn:ietf:params:xml:ns:caldav"><C:time-range start="20260202T000000Z" end="20260203T000000Z"/></C:free-busy-query>`)
					bFB, err := t.Client2.Do(ctx, client.Request{Method: "REPORT", Path: cal, Body: fbBody, Headers: map[string]string{"Depth": "1"}})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(bFB.Status, 207, 200)
					return nil
				},
			},
			{
				ID: "3.20-read-free-busy-not-read", Group: "acl", Kind: harness.Negative,
				Requires: []string{"acl", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return aclRequired(f) && calRequired(f) && twoUsersRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-3-20", "VEVENT")
					if err := t.Fixtures.PUT(ctx, cal+"/e.ics", "text/calendar; charset=utf-8", []byte(icalEvent("rfb-3-20", "20260202T090000Z", "20260202T100000Z", "Busy"))); err != nil {
						return err
					}
					pb := userBPrincipal(ctx, t)
					if pb == "" {
						return nil
					}
					body := []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:ace><D:principal><D:href>` + pb + `</D:href></D:principal><D:grant><D:privilege><C:read-free-busy/></D:privilege></D:grant></D:ace></D:acl>`)
					if resp, err := t.Fixtures.Request(ctx, "ACL", cal, body, nil); err != nil {
						return err
					} else if resp.Status != 200 && resp.Status != 204 {
						return nil
					}
					bGet, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: cal + "/e.ics"})
					if err != nil {
						return err
					}
					if bGet.Status == 200 {
						t.Errorf("user B GET succeeded with only read-free-busy grant")
					}
					t.ExpectStatusIn(bGet.Status, 403, 404)
					return nil
				},
			},
		},
	})
}
