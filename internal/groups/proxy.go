package groups

import (
	"context"
	"fmt"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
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

// proxyChildren PROPFINDs the own principal with Depth:1 and returns the
// hrefs (as sent, leading slash kept) of the calendar-proxy-read and
// calendar-proxy-write child principals, per caldav-proxy.txt §5.2.
func proxyChildren(ctx context.Context, t *harness.T) (read, write string, err error) {
	p := ownPrincipal(t)
	_, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "1", false, "<D:resourcetype/>")
	if err != nil {
		return "", "", err
	}
	if resp.Status != 207 {
		return "", "", fmt.Errorf("proxy principal PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", "", err
	}
	own := strictXMLResponse(root, p)
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		if response == own {
			continue
		}
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		if strictXMLFirst(resourcetype, davNamespace, "principal") == nil {
			continue
		}
		href := collectionHref(response)
		if strictXMLFirst(resourcetype, calendarserverNS, "calendar-proxy-read") != nil {
			if read != "" {
				t.Errorf("multiple calendar-proxy-read child principals found")
			}
			read = href
		}
		if strictXMLFirst(resourcetype, calendarserverNS, "calendar-proxy-write") != nil {
			if write != "" {
				t.Errorf("multiple calendar-proxy-write child principals found")
			}
			write = href
		}
	}
	return read, write, nil
}

// groupMembers reads DAV:group-member-set of a proxy principal.
func groupMembers(ctx context.Context, t *harness.T, proxyHref string) ([]string, error) {
	_, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(proxyHref, "/"), "0", false, "<D:group-member-set/>")
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("group-member-set PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, err
	}
	property := strictXMLProperty(strictXMLResponse(root, proxyHref), davNamespace, "group-member-set", 200)
	if property == nil {
		return nil, fmt.Errorf("group-member-set missing from successful PROPFIND for %s", proxyHref)
	}
	seen := map[string]bool{}
	var members []string
	for _, href := range strictXMLChildren(property, davNamespace, "href") {
		value := strictXMLText(href)
		if value == "" {
			t.Errorf("group-member-set contains an empty href")
			continue
		}
		canonical := strictHrefPath(value)
		if seen[canonical] {
			t.Errorf("group-member-set contains duplicate href %s", value)
			continue
		}
		seen[canonical] = true
		members = append(members, value)
	}
	return members, nil
}

func proxyForHrefs(ctx context.Context, t *harness.T, principal, property string) ([]string, bool, error) {
	_, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(principal, "/"), "0", false, `<CS:`+property+` xmlns:CS="`+csNS+`"/>`)
	if err != nil {
		return nil, false, err
	}
	if resp.Status != 207 {
		return nil, false, fmt.Errorf("%s PROPFIND returned HTTP %d", property, resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, false, err
	}
	response := strictXMLResponse(root, principal)
	success := strictXMLProperty(response, calendarserverNS, property, 200)
	missing := strictXMLProperty(response, calendarserverNS, property, 404)
	if success == nil && missing == nil || success != nil && missing != nil {
		return nil, false, fmt.Errorf("%s has an invalid propstat shape", property)
	}
	if missing != nil {
		return nil, false, nil
	}
	var hrefs []string
	for _, href := range strictXMLChildren(success, davNamespace, "href") {
		value := strictXMLText(href)
		if value == "" {
			return nil, false, fmt.Errorf("%s contains an empty href", property)
		}
		hrefs = append(hrefs, value)
	}
	return hrefs, true, nil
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

func strictSetGroupMembers(ctx context.Context, t *harness.T, proxyHref string, members []string) (bool, error) {
	resp, err := setGroupMembers(ctx, t, proxyHref, members)
	if err != nil {
		return false, err
	}
	if !strictExpectStatus(t, "group-member-set PROPPATCH", resp, 207) {
		return false, nil
	}
	ms := t.ExpectMultistatus(resp)
	r := strictResponse(t, ms, proxyHref, "group-member-set PROPPATCH")
	return strictExpectPropstat(t, "group-member-set PROPPATCH", r, davNamespace, "group-member-set", 200), nil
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
		if !strictSameHref(m, member) {
			updated = append(updated, m)
		}
	}
	ok, err := strictSetGroupMembers(ctx, t, proxyHref, updated)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("group-member-set removal was rejected")
	}
	return nil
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
					_, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false, "<D:resourcetype/>")
					if err != nil {
						return err
					}
					strictExpectStatus(t, "principal resourcetype PROPFIND", resp, 207)
					root, err := strictParseXML(resp.Body)
					if err != nil {
						t.Errorf("principal resourcetype returned malformed XML: %v", err)
						return nil
					}
					resourcetype := strictXMLProperty(strictXMLResponse(root, p), davNamespace, "resourcetype", 200)
					if resourcetype == nil {
						t.Errorf("principal %s not found with a successful resourcetype propstat", p)
						return nil
					}
					if strictXMLFirst(resourcetype, davNamespace, "principal") == nil {
						t.Errorf("principal resourcetype missing DAV:principal")
					}
					if strictXMLFirst(resourcetype, davNamespace, "collection") == nil {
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
					_, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", false,
						`<CS:calendar-proxy-read-for xmlns:CS="`+csNS+`"/>`,
						`<CS:calendar-proxy-write-for xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "proxy-for PROPFIND", resp, 207)
					root, err := strictParseXML(resp.Body)
					if err != nil {
						t.Errorf("proxy-for PROPFIND returned malformed XML: %v", err)
						return nil
					}
					response := strictXMLResponse(root, p)
					for _, prop := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
						success := strictXMLProperty(response, calendarserverNS, prop, 200)
						missing := strictXMLProperty(response, calendarserverNS, prop, 404)
						if success == nil && missing == nil || success != nil && missing != nil {
							t.Errorf("%s must have exactly one 200 or 404 propstat", prop)
							continue
						}
						if success == nil {
							continue
						}
						for _, href := range strictXMLChildren(success, davNamespace, "href") {
							value := strictXMLText(href)
							if _, valid := strictHTTPURL(value); !valid {
								t.Errorf("%s contains invalid principal URL %q", prop, value)
							}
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
					ok, err := strictSetGroupMembers(ctx, t, write, updated)
					if err != nil || !ok {
						return err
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
					ok, err := strictSetGroupMembers(ctx, t, write, updated)
					if err != nil {
						return err
					}
					if !ok {
						return nil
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
					strictExpectStatus(t, "user2 reverse proxy membership PROPFIND", resp, 207)
					root, err := strictParseXML(resp.Body)
					if err != nil {
						t.Errorf("user2 reverse proxy membership returned malformed XML: %v", err)
						return nil
					}
					response := strictXMLResponse(root, user2)
					membership := strictXMLProperty(response, davNamespace, "group-membership", 200)
					writeFor := strictXMLProperty(response, calendarserverNS, "calendar-proxy-write-for", 200)
					if !strictHrefSetContains(strictXMLHrefs(membership), write) {
						t.Errorf("user2 DAV:group-membership does not contain owner proxy-write URI %s", write)
					}
					if !strictHrefSetContains(strictXMLHrefs(writeFor), owner) {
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
					ok, err := strictSetGroupMembers(ctx, t, write, updated)
					if err != nil {
						return err
					}
					if !ok {
						return nil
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
					strictExpectStatus(t, "proxy-write delegate PUT", put, 200, 201, 204)
					t.Fixtures.Track(obj)
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "owner GET after proxy-write PUT", get, 200)
					if !ical.EqualUnordered(get.Body, evt) {
						t.Errorf("proxy-write PUT did not store the expected calendar data")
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
					ok, err := strictSetGroupMembers(ctx, t, read, updated)
					if err != nil {
						return err
					}
					if !ok {
						return nil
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
					strictExpectStatus(t, "proxy-read delegate GET", g, 200)
					if !ical.EqualUnordered(g.Body, evt) {
						t.Errorf("proxy-read delegate GET returned different calendar data")
					}
					pf, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    "/" + obj,
						Body:    dav.PropfindBody(false, "<D:getetag/>", "<D:current-user-privilege-set/>", `<C:calendar-data xmlns:C="urn:ietf:params:xml:ns:caldav"/>`),
						Headers: map[string]string{"Depth": "0"},
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "proxy-read delegate PROPFIND", pf, 207)
					root, err := strictParseXML(pf.Body)
					if err != nil {
						t.Errorf("proxy-read PROPFIND returned malformed XML: %v", err)
						return nil
					}
					privileges := strictXMLProperty(strictXMLResponse(root, obj), davNamespace, "current-user-privilege-set", 200)
					if strictXMLFirst(privileges, davNamespace, "read") == nil {
						t.Errorf("proxy-read delegate lacks DAV:read on %s", obj)
					}
					if strictXMLFirst(privileges, davNamespace, "write") != nil {
						t.Notef("read-only proxy profile also advertises DAV:write; operation denial is tested separately")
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
					ok, err := strictSetGroupMembers(ctx, t, write, updated)
					if err != nil {
						return err
					}
					if !ok {
						return nil
					}
					if t.Feats.ScheduleInboxURL == "" {
						t.Errorf("scheduling Inbox URL was not discovered")
					}
					for _, resource := range []string{t.Feats.ScheduleInboxURL, t.Feats.ScheduleOutboxURL} {
						if resource == "" {
							continue
						}
						resp, err := t.Client2.Do(ctx, client.Request{
							Method:  "PROPFIND",
							Path:    resource,
							Body:    dav.PropfindBody(false, "<D:current-user-privilege-set/>"),
							Headers: map[string]string{"Depth": "0"},
						})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "proxy-write privilege PROPFIND on "+resource, resp, 207)
						root, err := strictParseXML(resp.Body)
						if err != nil {
							t.Errorf("proxy-write privilege response returned malformed XML: %v", err)
							continue
						}
						privileges := strictXMLProperty(strictXMLResponse(root, resource), davNamespace, "current-user-privilege-set", 200)
						if privileges == nil {
							t.Errorf("%s omitted successful DAV:current-user-privilege-set", resource)
							continue
						}
						for _, want := range []struct{ space, local string }{{davNamespace, "read"}, {davNamespace, "write"}, {caldavNamespace, "schedule"}} {
							if strictXMLFirst(privileges, want.space, want.local) == nil {
								t.Errorf("%s lacks {%s}%s for proxy-write delegate", resource, want.space, want.local)
							}
						}
					}
					return nil
				},
			},
			{
				ID: "7.9-proxy-read-put-denied", Group: "calendar-proxy", Kind: harness.Negative,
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
					ok, err := strictSetGroupMembers(ctx, t, read, updated)
					if err != nil {
						return err
					}
					if !ok {
						return nil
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
					strictExpectNeedPrivileges(t, "read-only proxy PUT", resp)
					obj := cal + "/event-7-9.ics"
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					t.ExpectStatus(get.Status, 404)
					return nil
				},
			},
			{
				ID: "7.10-non-proxy-principal-denied", Group: "calendar-proxy", Kind: harness.Negative,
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
					strictExpectNeedPrivileges(t, "non-proxy PROPFIND", pf)
					g, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + obj})
					if err != nil {
						return err
					}
					strictExpectNeedPrivileges(t, "non-proxy GET", g)
					ownerGet, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "owner object after non-proxy denials", ownerGet, 200)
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
					ok, err := strictSetGroupMembers(ctx, t, write, updated)
					if err != nil {
						return err
					}
					if !ok {
						return nil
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
					strictExpectStatus(t, "proxy-write delegate GET before removal", g, 200)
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
					strictExpectNeedPrivileges(t, "GET after proxy membership removal", g2)
					ownerGet, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "owner object after proxy membership removal", ownerGet, 200)
					return nil
				},
			},
			{
				ID: "7.12-non-owner-proppatch-proxy-principal-denied", Group: "calendar-proxy", Kind: harness.Negative,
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
					members, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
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
					switch resp.Status {
					case 403:
						strictExpectNeedPrivileges(t, "non-owner group-member-set PROPPATCH", resp)
					case 207:
						ms := t.ExpectMultistatus(resp)
						r := strictResponse(t, ms, write, "non-owner group-member-set PROPPATCH")
						ps := strictPropstat(r, davNamespace, "group-member-set")
						if ps == nil {
							t.Errorf("non-owner group-member-set PROPPATCH omitted its propstat")
						} else if code, statusErr := dav.StatusCode(ps.Status); statusErr != nil || code >= 200 && code < 300 {
							t.Errorf("non-owner group-member-set update was not refused: status %q, error %v", ps.Status, statusErr)
						}
					default:
						t.Errorf("non-owner group-member-set PROPPATCH returned HTTP %d, want 403 or 207 with a failing propstat", resp.Status)
					}
					after, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					if !strictHrefSetEqual(members, after) {
						t.Errorf("unauthorized group-member-set update changed the member set")
					}
					return nil
				},
			},
			{
				ID: "7.13-proppatch-proxy-for-protected", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					p := ownPrincipal(t)
					for _, property := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
						before, beforePresent, err := proxyForHrefs(ctx, t, p, property)
						if err != nil {
							return err
						}
						body := []byte(`<?xml version="1.0" encoding="utf-8"?>` +
							`<D:propertyupdate xmlns:D="DAV:" xmlns:CS="` + csNS + `">` +
							`<D:set><D:prop><CS:` + property + `><D:href>` + p + `</D:href></CS:` + property + `></D:prop></D:set></D:propertyupdate>`)
						resp, err := t.Fixtures.Request(ctx, "PROPPATCH", strings.TrimPrefix(p, "/"), body, nil)
						if err != nil {
							return err
						}
						r := strictProtectedPropupdateResponse(t, "protected "+property+" PROPPATCH", p, resp)
						if r != nil {
							ps := strictPropstat(r, calendarserverNS, property)
							if ps == nil {
								t.Errorf("protected %s PROPPATCH omitted its propstat", property)
							} else if code, statusErr := dav.StatusCode(ps.Status); statusErr != nil {
								t.Errorf("protected %s propstat: %v", property, statusErr)
							} else if code >= 200 && code < 300 {
								t.Errorf("protected %s unexpectedly succeeded with propstat %d", property, code)
							} else if code != 403 {
								t.Notef("protected %s failure used propstat %d instead of the usual 403", property, code)
							}
						}
						strictNoteXMLElement(t, "protected "+property+" PROPPATCH", resp.Body, davNamespace, "cannot-modify-protected-property")
						after, afterPresent, err := proxyForHrefs(ctx, t, p, property)
						if err != nil {
							return err
						}
						if beforePresent != afterPresent || !strictHrefSetEqual(before, after) {
							t.Errorf("protected PROPPATCH changed %s", property)
						}
					}
					return nil
				},
			},
			{
				ID: "7.14-group-member-non-principal", Group: "calendar-proxy", Kind: harness.Negative,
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
					if !strictExpectStatus(t, "non-principal group-member-set PROPPATCH", resp, 207) {
						return nil
					}
					ms := t.ExpectMultistatus(resp)
					r := strictResponse(t, ms, write, "non-principal group-member-set PROPPATCH")
					ps := strictPropstat(r, davNamespace, "group-member-set")
					if ps == nil {
						t.Errorf("non-principal group-member-set PROPPATCH omitted its propstat")
					} else if code, statusErr := dav.StatusCode(ps.Status); statusErr != nil {
						t.Errorf("non-principal group-member-set propstat: %v", statusErr)
					} else if code >= 200 && code < 300 {
						t.Errorf("non-principal group member unexpectedly succeeded with propstat %d", code)
					} else {
						t.Notef("non-principal group-member-set failure used propstat %d", code)
					}
					after, err := groupMembers(ctx, t, write)
					if err != nil {
						return err
					}
					if !strictHrefSetEqual(members, after) {
						t.Errorf("rejected group-member-set update changed the old member set: before %v, after %v", members, after)
					}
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
				ID: "7.16-allprop-proxy-for", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy"}, RequiresFunc: proxyRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					// §5.3: CS:calendar-proxy-read-for/-write-for SHOULD NOT
					// appear in an allprop response.
					p := ownPrincipal(t)
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(p, "/"), "0", true)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "proxy-for allprop", resp, 207)
					if ms == nil {
						return nil
					}
					r := strictResponse(t, ms, p, "proxy-for allprop")
					for _, prop := range []string{"calendar-proxy-read-for", "calendar-proxy-write-for"} {
						if strictPropstat(r, calendarserverNS, prop, 200) != nil {
							t.Notef("SHOULD NOT: allprop on principal returned CS:%s", prop)
						}
					}
					return nil
				},
			},
			{
				ID: "19i.1-proxy-group-membership", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: strictProxyMembershipRun,
			},
			{
				ID: "19i.3-proxy-privilege-matrix", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: proxySchedRequired,
				Run: strictProxyPrivilegeRun,
			},
			{
				ID: "19i.3a-proxy-operational-denial", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: proxySchedRequired,
				Run: strictProxyDenialRun,
			},
			{
				ID: "19i.4-proxy-membership-removal", Group: "calendar-proxy", Kind: harness.Positive,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: proxySchedRequired,
				Run: strictProxyRemovalRun,
			},
			{
				ID: "19i.4a-invalid-group-hrefs", Group: "calendar-proxy", Kind: harness.Negative,
				Requires: []string{"calendar-proxy", "calendar-access"}, RequiresFunc: twoUsersProxy,
				Run: strictProxyInvalidRun,
			},
		},
	})
}
