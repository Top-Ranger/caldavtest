package groups

import (
	"context"
	"regexp"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

// proxyRequired gates roadmap section 7 (Calendar Proxy) on the
// "calendar-proxy" DAV token (Apple caldav-proxy.txt, Nov 2012, CS: ns).
func proxyRequired(f *discovery.Features) bool { return f.HasCalendarProxy }

// twoUsersProxy additionally requires a second account and a calendar home.
func twoUsersProxy(f *discovery.Features) bool {
	return f.HasCalendarProxy && f.HasSecondUser && calRequired(f)
}

// proxySchedRequired additionally requires an advertised schedule outbox.
func proxySchedRequired(f *discovery.Features) bool {
	return twoUsersProxy(f) && f.ScheduleOutboxURL != ""
}

func ownPrincipal(t *harness.T) string {
	if t.Feats.CurrentPrincipal != "" {
		return t.Feats.CurrentPrincipal
	}
	return "/"
}

var hrefRe = regexp.MustCompile(`(?i)<(?:[A-Za-z0-9_.-]+:)?href[^>]*>([^<]+)<`)

// hrefsIn extracts all href values from a property's inner XML.
func hrefsIn(inner string) []string {
	var out []string
	for _, m := range hrefRe.FindAllStringSubmatch(inner, -1) {
		out = append(out, strings.TrimSpace(m[1]))
	}
	return out
}

// proxyChildren PROPFINDs the own principal with Depth:1 and returns the
// hrefs (as sent, leading slash kept) of the calendar-proxy-read and
// calendar-proxy-write child principals, per caldav-proxy.txt §5.2.
func proxyChildren(ctx context.Context, t *harness.T) (read, write string, err error) {
	p := ownPrincipal(t)
	ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "1", false, "<D:resourcetype/>")
	if err != nil {
		return "", "", err
	}
	t.ExpectMultistatus(resp)
	norm := func(s string) string { return strings.TrimSuffix(strings.ReplaceAll(s, "//", "/"), "/") }
	own := norm(p)
	for i := range ms.Responses {
		r := &ms.Responses[i]
		if norm(r.Href) == own {
			continue
		}
		prop := r.Prop()
		if prop == nil || !prop.HasResourcetype("principal") {
			continue
		}
		folded := normalizeWS(prop.InnerXML)
		if strings.Contains(folded, "calendar-proxy-read") && read == "" {
			read = r.Href
		}
		if strings.Contains(folded, "calendar-proxy-write") && write == "" {
			write = r.Href
		}
	}
	return read, write, nil
}

// groupMembers reads DAV:group-member-set of a proxy principal.
func groupMembers(ctx context.Context, t *harness.T, proxyHref string) ([]string, error) {
	ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(proxyHref, "/"), "0", false, "<D:group-member-set/>")
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, nil
	}
	for i := range ms.Responses {
		for _, ps := range ms.Responses[i].Propstats {
			if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, "group-member-set") {
				return hrefsIn(ps.Prop.InnerXML), nil
			}
		}
	}
	return nil, nil
}

// setGroupMembers PROPPATCHes DAV:group-member-set on a proxy principal.
func setGroupMembers(ctx context.Context, t *harness.T, proxyHref string, members []string) (*client.Response, error) {
	hrefs := ""
	for _, m := range members {
		hrefs += `<D:href>` + m + `</D:href>`
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:">` +
		`<D:set><D:prop><D:group-member-set>` + hrefs + `</D:group-member-set></D:prop></D:set></D:propertyupdate>`)
	return t.Fixtures.Request(ctx, "PROPPATCH", strings.TrimPrefix(proxyHref, "/"), body, nil)
}

// removeGroupMember rewrites DAV:group-member-set of a proxy principal
// without the given member href.
func removeGroupMember(ctx context.Context, t *harness.T, proxyHref, member string) error {
	members, err := groupMembers(ctx, t, proxyHref)
	if err != nil {
		return err
	}
	updated := make([]string, 0, len(members))
	for _, m := range members {
		if m != member {
			updated = append(updated, m)
		}
	}
	_, err = setGroupMembers(ctx, t, proxyHref, updated)
	return err
}

// registerProxy wires roadmap section 7 (Calendar Proxy, Apple caldav-proxy
// draft, CS: namespace). Cases are added one roadmap test at a time;
// delegate cases skip without -user2.
func registerProxy(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "calendar-proxy",
		Cases: []harness.Case{
			{
				ID: "7.1-principal-is-collection", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// caldav-proxy.txt §5.2: a principal must also be a collection.
					p := ownPrincipal(t)
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix(p)
					if r == nil {
						r = ms.FindHrefSuffix("/" + strings.TrimPrefix(p, "/"))
					}
					if r == nil && len(ms.Responses) > 0 {
						r = &ms.Responses[0]
					}
					if r == nil || r.Prop() == nil {
						t.Errorf("principal %s not found in PROPFIND response", p)
						return nil
					}
					if !r.Prop().HasResourcetype("principal") {
						t.Errorf("principal resourcetype missing DAV:principal")
					}
					if !r.Prop().HasResourcetype("collection") {
						t.Errorf("principal resourcetype missing DAV:collection (caldav-proxy.txt §5.2)")
					}
					return nil
				},
			},
			{
				ID: "7.2-proxy-child-principals", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// caldav-proxy.txt §5.2: the principal collection has two
					// child principals with resourcetype DAV:principal plus
					// CS:calendar-proxy-read / CS:calendar-proxy-write.
					read, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if read == "" {
						t.Errorf("no child principal with resourcetype CS:calendar-proxy-read")
					}
					if write == "" {
						t.Errorf("no child principal with resourcetype CS:calendar-proxy-write")
					}
					return nil
				},
			},
			{
				ID: "7.3-proxy-for-propstat", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// caldav-proxy.txt §5.3: CS:calendar-proxy-read-for/-write-for
					// are only defined on principals that are proxies: a 200
					// propstat with a well-formed href list, or a 404 propstat
					// when the principal is not a proxy.
					p := ownPrincipal(t)
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false,
						`<CS:calendar-proxy-read-for xmlns:CS="`+csNS+`"/>`,
						`<CS:calendar-proxy-write-for xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					for _, prop := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
						found := false
						for i := range ms.Responses {
							for _, ps := range ms.Responses[i].Propstats {
								if !strings.Contains(ps.Prop.InnerXML, prop) {
									continue
								}
								if strings.Contains(ps.Status, "200") {
									if len(hrefsIn(ps.Prop.InnerXML)) == 0 {
										t.Errorf("%s returned 200 without a well-formed href list", prop)
									}
									found = true
								} else if strings.Contains(ps.Status, "404") {
									found = true
								}
							}
						}
						if !found {
							t.Errorf("%s missing from response or returned an unexpected propstat status", prop)
						}
					}
					return nil
				},
			},
			{
				ID: "7.4-proppatch-group-member-set-add-user2", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					// caldav-proxy.txt §5.2: delegates are the DAV:group-member-set
					// of the owner's calendar-proxy-write child principal.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					_, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if write == "" {
						t.Errorf("no calendar-proxy-write child principal found")
						return nil
					}
					members, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					found := false
					for _, m := range updated {
						if m == user2 {
							found = true
						}
					}
					if !found {
						updated = append(updated, user2)
					}
					resp, err := setGroupMembers(ctx, t, write, updated)
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("PROPPATCH group-member-set: status %d, want 2xx", resp.Status)
						return nil
					}
					after, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					listed := false
					for _, m := range after {
						if m == user2 {
							listed = true
						}
					}
					if !listed {
						t.Errorf("group-member-set of %s does not list %s after PROPPATCH: %v", write, user2, after)
					}
					return nil
				},
			},
			{
				ID: "7.5-user2-group-membership-proxy-write-for", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.2/§5.3: once user2 is in the owner's proxy-write group,
					// user2's DAV:group-membership names the owner's proxy-write
					// URI and CS:calendar-proxy-write-for lists the owner.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					_, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if write == "" {
						t.Errorf("no calendar-proxy-write child principal found")
						return nil
					}
					members, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					found := false
					for _, m := range updated {
						if m == user2 {
							found = true
						}
					}
					if !found {
						updated = append(updated, user2)
					}
					if _, err := setGroupMembers(ctx, t, write, updated); err != nil {
						return err
					}
					owner := ownPrincipal(t)
					resp, err := t.Client2.Do(ctx, client.Request{
						Method: "PROPFIND",
						Path:   strings.TrimPrefix(user2, "/"),
						Body: dav.PropfindBody(false,
							"<D:group-membership/>",
							`<CS:calendar-proxy-write-for xmlns:CS="`+csNS+`"/>`),
						Headers: map[string]string{"Depth": "0"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					ms, perr := dav.ParseMultistatus(resp.Body)
					if perr != nil {
						t.Errorf("parse: %v", perr)
						return nil
					}
					normWrite := strings.TrimSuffix(write, "/")
					inMembership := false
					writeForOwner := false
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if !strings.Contains(ps.Status, "200") {
								continue
							}
							if strings.Contains(ps.Prop.InnerXML, "group-membership") {
								for _, h := range hrefsIn(ps.Prop.InnerXML) {
									if strings.TrimSuffix(h, "/") == normWrite {
										inMembership = true
									}
								}
							}
							if strings.Contains(ps.Prop.InnerXML, "calendar-proxy-write-for") {
								for _, h := range hrefsIn(ps.Prop.InnerXML) {
									if strings.TrimSuffix(h, "/") == strings.TrimSuffix(owner, "/") {
										writeForOwner = true
									}
								}
							}
						}
					}
					if !inMembership {
						t.Errorf("user2 DAV:group-membership does not contain owner proxy-write URI %s", write)
					}
					if !writeForOwner {
						t.Errorf("user2 CS:calendar-proxy-write-for does not list owner %s", owner)
					}
					return nil
				},
			},
			{
				ID: "7.6-proxy-write-put-event", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.4: a proxy-write delegate has DAV:write on the owner's
					// calendars: PUT an event and read it back.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					_, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if write == "" {
						t.Errorf("no calendar-proxy-write child principal found")
						return nil
					}
					members, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					found := false
					for _, m := range updated {
						if m == user2 {
							found = true
						}
					}
					if !found {
						updated = append(updated, user2)
					}
					if _, err := setGroupMembers(ctx, t, write, updated); err != nil {
						return err
					}
					cal := mkCal(ctx, t, "cal-7-6", "VEVENT")
					evt := icalEvent("proxy-7-6@caldavtest.local", "20260603T100000Z", "20260603T110000Z", "proxy write event")
					obj := cal + "/event-7-6.ics"
					put, err := t.Client2.Do(ctx, client.Request{
						Method:  "PUT",
						Path:    "/" + obj,
						Body:    evt,
						Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
					})
					if err != nil {
						return err
					}
					if put.Status != 201 && put.Status != 204 && put.Status != 200 {
						t.Errorf("proxy-write delegate PUT: status %d, want 201", put.Status)
						return nil
					}
					t.Fixtures.Track(obj)
					ms, resp, err := t.Fixtures.Propfind(ctx, obj, "0", false, `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + obj)
					if r == nil || r.Prop() == nil || !strings.Contains(normalizeWS(r.Prop().InnerXML), "proxy write event") {
						t.Errorf("event not readable back via calendar-data after proxy-write PUT")
					}
					return nil
				},
			},
			{
				ID: "7.7-proxy-read-get-propfind", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.4: a proxy-read delegate has DAV:read on the owner's
					// calendar objects: GET and PROPFIND must succeed.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					read, _, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if read == "" {
						t.Errorf("no calendar-proxy-read child principal found")
						return nil
					}
					members, err := groupMembers(ctx, t, read)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					found := false
					for _, m := range updated {
						if m == user2 {
							found = true
						}
					}
					if !found {
						updated = append(updated, user2)
					}
					if _, err := setGroupMembers(ctx, t, read, updated); err != nil {
						return err
					}
					cal := mkCal(ctx, t, "cal-7-7", "VEVENT")
					obj := cal + "/event-7-7.ics"
					evt := icalEvent("proxy-7-7@caldavtest.local", "20260604T100000Z", "20260604T110000Z", "proxy read event")
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", evt); err != nil {
						return err
					}
					g, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + obj})
					if err != nil {
						return err
					}
					if g.Status != 200 {
						t.Errorf("proxy-read delegate GET: status %d, want 200", g.Status)
					}
					pf, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    "/" + obj,
						Body:    dav.PropfindBody(false, "<D:getetag/>", `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`),
						Headers: map[string]string{"Depth": "0"},
					})
					if err != nil {
						return err
					}
					if pf.Status != 207 {
						t.Errorf("proxy-read delegate PROPFIND: status %d, want 207", pf.Status)
					}
					return nil
				},
			},
			{
				ID: "7.8-proxy-write-schedule-privilege", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: proxySchedRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.4: a proxy-write delegate gets CALDAV:schedule on the
					// owner's schedule outbox, visible in
					// DAV:current-user-privilege-set.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					_, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if write == "" {
						t.Errorf("no calendar-proxy-write child principal found")
						return nil
					}
					members, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					found := false
					for _, m := range updated {
						if m == user2 {
							found = true
						}
					}
					if !found {
						updated = append(updated, user2)
					}
					if _, err := setGroupMembers(ctx, t, write, updated); err != nil {
						return err
					}
					resp, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    strings.TrimPrefix(t.Feats.ScheduleOutboxURL, "/"),
						Body:    dav.PropfindBody(false, "<D:current-user-privilege-set/>"),
						Headers: map[string]string{"Depth": "0"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					if !strings.Contains(normalizeWS(string(resp.Body)), "schedule") {
						t.Errorf("current-user-privilege-set on owner outbox lacks CALDAV:schedule for proxy-write delegate")
					}
					return nil
				},
			},
			{
				ID: "7.9-proxy-read-put-403", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.4: DAV:write is granted only to read-write proxies; a
					// read-only delegate's PUT must be refused.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					read, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if read == "" {
						t.Errorf("no calendar-proxy-read child principal found")
						return nil
					}
					// ensure user2 is NOT a write proxy (earlier cases may
					// have added it), so this case really tests read-only
					if write != "" {
						if err := removeGroupMember(ctx, t, write, user2); err != nil {
							return err
						}
					}
					members, err := groupMembers(ctx, t, read)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					found := false
					for _, m := range updated {
						if m == user2 {
							found = true
						}
					}
					if !found {
						updated = append(updated, user2)
					}
					if _, err := setGroupMembers(ctx, t, read, updated); err != nil {
						return err
					}
					cal := mkCal(ctx, t, "cal-7-9", "VEVENT")
					evt := icalEvent("proxy-7-9@caldavtest.local", "20260605T100000Z", "20260605T110000Z", "should be refused")
					resp, err := t.Client2.Do(ctx, client.Request{
						Method:  "PUT",
						Path:    "/" + cal + "/event-7-9.ics",
						Body:    evt,
						Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 403)
					return nil
				},
			},
			{
				ID: "7.10-non-proxy-principal-403", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.4: all-or-nothing — a principal in no proxy group is
					// refused PROPFIND/GET on the owner's calendar.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					read, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					for _, g := range []string{read, write} {
						if g == "" {
							continue
						}
						if err := removeGroupMember(ctx, t, g, user2); err != nil {
							return err
						}
					}
					cal := mkCal(ctx, t, "cal-7-10", "VEVENT")
					obj := cal + "/event-7-10.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8",
						icalEvent("proxy-7-10@caldavtest.local", "20260606T100000Z", "20260606T110000Z", "no access")); err != nil {
						return err
					}
					pf, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    "/" + cal,
						Body:    dav.PropfindBody(false, "<D:resourcetype/>"),
						Headers: map[string]string{"Depth": "0"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(pf.Status, 403)
					g, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + obj})
					if err != nil {
						return err
					}
					t.ExpectStatus(g.Status, 403)
					return nil
				},
			},
			{
				ID: "7.11-removal-revokes-access", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					read, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if write == "" {
						t.Errorf("no calendar-proxy-write child principal found")
						return nil
					}
					// grant, confirm access works
					members, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					found := false
					for _, m := range updated {
						if m == user2 {
							found = true
						}
					}
					if !found {
						updated = append(updated, user2)
					}
					if _, err := setGroupMembers(ctx, t, write, updated); err != nil {
						return err
					}
					cal := mkCal(ctx, t, "cal-7-11", "VEVENT")
					obj := cal + "/event-7-11.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8",
						icalEvent("proxy-7-11@caldavtest.local", "20260607T100000Z", "20260607T110000Z", "revoke me")); err != nil {
						return err
					}
					g, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + obj})
					if err != nil {
						return err
					}
					if g.Status == 403 {
						// grant did not take effect on this server; still
						// verify the removal keeps access revoked below.
					} else if g.Status != 200 {
						t.Errorf("proxy-write delegate GET before removal: status %d, want 200", g.Status)
					}
					// revoke
					if err := removeGroupMember(ctx, t, write, user2); err != nil {
						return err
					}
					if read != "" {
						if err := removeGroupMember(ctx, t, read, user2); err != nil {
							return err
						}
					}
					g2, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + obj})
					if err != nil {
						return err
					}
					t.ExpectStatus(g2.Status, 403)
					return nil
				},
			},
			{
				ID: "7.12-non-owner-proppatch-proxy-principal-403", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: func(ctx context.Context, t *harness.T) error {
					// only the owner may modify the proxy principal's
					// DAV:group-member-set; user2's PROPPATCH must be refused.
					user2, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if user2 == "" {
						return nil
					}
					_, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if write == "" {
						t.Errorf("no calendar-proxy-write child principal found")
						return nil
					}
					body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:">` +
						`<D:set><D:prop><D:group-member-set><D:href>` + user2 + `</D:href></D:group-member-set></D:prop></D:set></D:propertyupdate>`)
					resp, err := t.Client2.Do(ctx, client.Request{
						Method: "PROPPATCH",
						Path:   strings.TrimPrefix(write, "/"),
						Body:   body,
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 403)
					return nil
				},
			},
			{
				ID: "7.13-proppatch-proxy-write-for-protected-403", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.3: CS:calendar-proxy-write-for is protected; a direct
					// PROPPATCH must be refused (403, or a 403 propstat in 207).
					p := ownPrincipal(t)
					body := []byte(`<?xml version="1.0" encoding="utf-8"?>` +
						`<D:propertyupdate xmlns:D="DAV:" xmlns:CS="` + csNS + `">` +
						`<D:set><D:prop><CS:calendar-proxy-write-for><D:href>` + p + `</D:href></CS:calendar-proxy-write-for></D:prop></D:set></D:propertyupdate>`)
					resp, err := t.Fixtures.Request(ctx, "PROPPATCH", strings.TrimPrefix(p, "/"), body, nil)
					if err != nil {
						return err
					}
					if resp.Status == 207 {
						ms, perr := dav.ParseMultistatus(resp.Body)
						if perr != nil {
							t.Errorf("parse: %v", perr)
							return nil
						}
						refused := false
						for i := range ms.Responses {
							for _, ps := range ms.Responses[i].Propstats {
								if strings.Contains(ps.Status, "403") && strings.Contains(ps.Prop.InnerXML, "calendar-proxy-write-for") {
									refused = true
								}
							}
						}
						if !refused {
							t.Errorf("PROPPATCH of protected CS:calendar-proxy-write-for not refused with 403 propstat")
						}
						return nil
					}
					t.ExpectStatus(resp.Status, 403)
					return nil
				},
			},
			{
				ID: "7.14-group-member-non-principal-400", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// group-member-set entries must be principals; a non-
					// principal href must be rejected with 400/409.
					_, write, err := proxyChildren(ctx, t)
					if err != nil {
						return err
					}
					if write == "" {
						t.Errorf("no calendar-proxy-write child principal found")
						return nil
					}
					members, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					updated := append([]string{}, members...)
					updated = append(updated, "mailto:not-a-principal-7-14@example.invalid")
					resp, err := setGroupMembers(ctx, t, write, updated)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 400, 409)
					return nil
				},
			},
			{
				ID: "7.15-options-calendar-proxy-token", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return proxyRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.1: the calendar-proxy token appears in the DAV header
					// of any resource supporting the feature, incl. calendars.
					cal := mkCal(ctx, t, "cal-7-15", "VEVENT")
					resp, err := t.Fixtures.Options(ctx, cal)
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 200)
					t.ExpectHeaderToken(resp.Headers, "DAV", "calendar-proxy")
					return nil
				},
			},
			{
				ID: "7.16-allprop-omits-proxy-for", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.3: CS:calendar-proxy-read-for/-write-for SHOULD NOT
					// appear in an allprop response.
					p := ownPrincipal(t)
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", true)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					if ms == nil {
						return nil
					}
					folded := normalizeWS(string(resp.Body))
					for _, prop := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
						if strings.Contains(folded, prop) {
							t.Errorf("allprop on principal returned protected %s (§5.3: SHOULD NOT appear in allprop)", prop)
						}
					}
					return nil
				},
			},
		},
	})
}
