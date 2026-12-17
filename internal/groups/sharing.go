package groups

import (
	"context"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const csNS = "http://calendarserver.org/ns/"

// csShareRequired gates the CalendarServer sharing group (Apple "CalDAV
// Sharing and Publishing" notes, September 2012) on its DAV token.
func csShareRequired(f *discovery.Features) bool {
	return f.DAVTokens["calendarserver-sharing"]
}

// davShareRequired gates the WebDAV resource sharing group
// (draft-pot-webdav-resource-sharing-04) on its DAV token.
func davShareRequired(f *discovery.Features) bool {
	return f.DAVTokens["resource-sharing"]
}

// twoUsersCS requires the CS sharing token plus a working second account.
func twoUsersCS(f *discovery.Features) bool { return csShareRequired(f) && f.HasSecondUser }

// twoUsersDAV requires the resource-sharing token plus a second account.
func twoUsersDAV(f *discovery.Features) bool { return davShareRequired(f) && f.HasSecondUser }

// user2Principal resolves the second user's current-user-principal href.
func user2Principal(ctx context.Context, t *harness.T) (string, error) {
	if t.Client2 == nil {
		return "", nil
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    "/",
		Body:    dav.PropfindBody(false, "<D:current-user-principal/>"),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		if p := ms.Responses[i].Prop(); p != nil && p.CurrentUserPrincipal.Href != "" {
			return p.CurrentUserPrincipal.Href, nil
		}
	}
	return "", nil
}

// user2Mailto returns the second user's first calendar user address
// (mailto: URI), used as the CS:share invitee href.
func user2Mailto(ctx context.Context, t *harness.T) (string, error) {
	p, err := user2Principal(ctx, t)
	if err != nil || p == "" {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    p,
		Body:    dav.PropfindBody(false, `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		if p := ms.Responses[i].Prop(); p != nil && len(p.CalendarUserAddressSet.Hrefs) > 0 {
			return p.CalendarUserAddressSet.Hrefs[0], nil
		}
	}
	return "", nil
}

// user2NotificationURL returns user2's CS:notification-URL href, if any.
func user2NotificationURL(ctx context.Context, t *harness.T) (string, error) {
	p, err := user2Principal(ctx, t)
	if err != nil || p == "" {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    p,
		Body:    dav.PropfindBody(false, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		for _, ps := range ms.Responses[i].Propstats {
			if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, "notification-URL") {
				h := ps.Prop.InnerXML
				s := strings.Index(h, "<href>")
				if s < 0 {
					s = strings.Index(h, ":href>")
				}
				if s >= 0 {
					rest := h[s:]
					e := strings.Index(rest, "</")
					if e > 0 {
						v := rest[strings.Index(rest, ">")+1 : e]
						return strings.TrimSpace(v), nil
					}
				}
			}
		}
	}
	return "", nil
}

// ownerNotificationURL returns the current (first) user's CS:notification-URL.
func ownerNotificationURL(ctx context.Context, t *harness.T) (string, error) {
	principal := t.Feats.CurrentPrincipal
	if principal == "" {
		principal = "/"
	}
	resp, err := t.Client.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    principal,
		Body:    dav.PropfindBody(false, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		for _, ps := range ms.Responses[i].Propstats {
			if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, "notification-URL") {
				h := ps.Prop.InnerXML
				s := strings.Index(h, "<href>")
				if s < 0 {
					s = strings.Index(h, ":href>")
				}
				if s >= 0 {
					rest := h[s:]
					e := strings.Index(rest, "</")
					if e > 0 {
						return strings.TrimSpace(rest[strings.Index(rest, ">")+1 : e]), nil
					}
				}
			}
		}
	}
	return "", nil
}

// user2CalendarHome returns user2's first calendar-home-set href.
func user2CalendarHome(ctx context.Context, t *harness.T) (string, error) {
	p, err := user2Principal(ctx, t)
	if err != nil || p == "" {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    p,
		Body:    dav.PropfindBody(false, `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`),
		Headers: map[string]string{"Depth": "0"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		if p := ms.Responses[i].Prop(); p != nil && len(p.CalendarHomeSet.Hrefs) > 0 {
			return p.CalendarHomeSet.Hrefs[0], nil
		}
	}
	return "", nil
}

// inviteNotificationHref finds the href of user2's CS:invite-notification
// resource in the notification collection.
func inviteNotificationHref(ctx context.Context, t *harness.T, cal string) (string, error) {
	notif, err := user2NotificationURL(ctx, t)
	if err != nil || notif == "" {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    notif,
		Body:    dav.PropfindBody(true),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		invite := false
		for _, ps := range ms.Responses[i].Propstats {
			if strings.Contains(ps.Prop.InnerXML, "invite-notification") {
				invite = true
			}
		}
		if !invite {
			continue
		}
		body, err := inviteNotificationBody(ctx, t, ms.Responses[i].Href)
		if err != nil {
			return "", err
		}
		if strings.Contains(body, "/"+cal) {
			return ms.Responses[i].Href, nil
		}
	}
	return "", nil
}

func inviteNotificationBody(ctx context.Context, t *harness.T, notifHref string) (string, error) {
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "GET",
		Path:   notifHref,
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 200 {
		return "", nil
	}
	return string(resp.Body), nil
}

// inviteUID extracts the CS:uid of the invitation a notification names.
func inviteUID(notifBody string) string {
	folded := normalizeWS(notifBody)
	i := strings.Index(folded, "<uid")
	if i < 0 {
		return ""
	}
	rest := folded[i:]
	if j := strings.Index(rest, ">"); j >= 0 {
		rest = rest[j+1:]
		if k := strings.Index(rest, "<"); k >= 0 {
			return strings.TrimSpace(rest[:k])
		}
	}
	return ""
}

// csInviteReplyBody builds the CS:invite-reply POST body of the Apple
// sharing draft (Section 5.4.1): the reply is identified by the invite
// uid and the URL of the shared calendar.
func csInviteReplyBody(uid, hosturl, action string) []byte {
	a := `<CS:invite-accepted/>`
	if action == "decline" {
		a = `<CS:invite-declined/>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<CS:invite-reply xmlns:CS="` + csNS + `" xmlns:D="DAV:">` +
		a +
		`<CS:hosturl><D:href>` + hosturl + `</D:href></CS:hosturl>` +
		`<CS:in-reply-to>` + uid + `</CS:in-reply-to>` +
		`</CS:invite-reply>`)
}

// csInviteAcceptShare shares cal with user2 at the given mode, has user2
// accept, and returns the mounted collection href in user2's home that carries
// the given displayname.
func csInviteAcceptShare(ctx context.Context, t *harness.T, cal, displayname, mode string) (string, error) {
	sharee, err := user2Mailto(ctx, t)
	if err != nil {
		return "", err
	}
	if sharee == "" {
		return "", nil
	}
	if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", mode), nil); err != nil {
		return "", err
	}
	notifHref, err := inviteNotificationHref(ctx, t, cal)
	if err != nil || notifHref == "" {
		return "", err
	}
	notifBody, err := inviteNotificationBody(ctx, t, notifHref)
	if err != nil {
		return "", err
	}
	home2, err := user2CalendarHome(ctx, t)
	if err != nil || home2 == "" {
		return "", err
	}
	if _, err := t.Client2.Do(ctx, client.Request{
		Method: "POST",
		Path:   home2,
		Body:   csInviteReplyBody(inviteUID(notifBody), "/"+cal, "accept"),
	}); err != nil {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    home2,
		Body:    dav.PropfindBody(false, "<D:resourcetype/>", "<D:displayname/>"),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		p := ms.Responses[i].Prop()
		if p != nil && p.HasResourcetype("calendar") && strings.TrimSpace(p.Displayname) == displayname {
			return strings.TrimPrefix(ms.Responses[i].Href, "/"), nil
		}
	}
	return "", nil
}

// davShareBody builds a DAV:share-resource POST body (draft-pot-webdav-
// resource-sharing-04) granting shareeHref the given access (read,
// read-write, no-access).
func davShareBody(shareeHref, access string) []byte {
	a := `<D:read/>`
	switch access {
	case "read-write":
		a = `<D:read-write/>`
	case "no-access":
		a = `<D:no-access/>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<D:share-resource xmlns:D="DAV:">` +
		`<D:sharee><D:href>` + shareeHref + `</D:href>` +
		`<D:share-access>` + a + `</D:share-access></D:sharee>` +
		`</D:share-resource>`)
}

// davFindMount returns the href (no leading slash) of user2's mounted
// collection whose DAV:share-resource-uri points at origPath.
func davFindMount(ctx context.Context, t *harness.T, origPath string) (string, error) {
	home2, err := user2CalendarHome(ctx, t)
	if err != nil || home2 == "" {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    home2,
		Body:    dav.PropfindBody(false, "<D:resourcetype/>", "<D:share-resource-uri/>"),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", nil
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		return "", err
	}
	for i := range ms.Responses {
		p := ms.Responses[i].Prop()
		if p != nil && p.HasResourcetype("collection") && strings.Contains(p.InnerXML, origPath) {
			return strings.TrimPrefix(ms.Responses[i].Href, "/"), nil
		}
	}
	return "", nil
}

// csShareBody builds a CS:share POST body inviting href with the given mode
// ("read-write" or "read").
func csShareBody(shareeHref, commonName, mode string) []byte {
	m := `<CS:read/>`
	if mode == "read-write" {
		m = `<CS:read-write/>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<CS:share xmlns:CS="` + csNS + `" xmlns:D="DAV:">` +
		`<CS:set><D:href>` + shareeHref + `</D:href>` +
		`<CS:common-name>` + commonName + `</CS:common-name>` + m +
		`</CS:set></CS:share>`)
}

// registerSharing wires roadmap section 18 (sharing drafts). Cases are
// added one roadmap test at a time; sharee-side cases skip without -user2.
func registerSharing(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "sharing-cs",
		Cases: []harness.Case{
			{
				ID: "18.1-notification-url-on-principal", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing"}, RequiresFunc: csShareRequired,
				Run: func(ctx context.Context, t *harness.T) error {
					principal := t.Feats.CurrentPrincipal
					if principal == "" {
						principal = "/"
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(principal, "/"), "0", false,
						`<CS:notification-URL xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					found := false
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, "notification-URL") && strings.Contains(ps.Prop.InnerXML, "href") {
								found = true
							}
						}
					}
					if !found {
						t.Errorf("principal does not expose CS:notification-URL with a href")
					}
					return nil
				},
			},
			{
				ID: "18.2-cs-share-invite-user2", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						sharee, err = user2Principal(ctx, t)
						if err != nil {
							return err
						}
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-2", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil)
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("CS:share POST: status %d, want 2xx", resp.Status)
						return nil
					}
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<CS:invite xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					invited := false
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, sharee) {
								invited = true
							}
						}
					}
					if !invited {
						t.Errorf("CS:invite property does not list sharee %q", sharee)
					}
					return nil
				},
			},
			{
				ID: "18.3-allowed-sharing-modes", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return csShareRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-3", "VEVENT")
					ms, resp, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					r := ms.FindHrefSuffix("/" + cal)
					if r == nil || r.Prop() == nil || !strings.Contains(r.Prop().InnerXML, "allowed-sharing-modes") {
						t.Errorf("allowed-sharing-modes not returned for %s", cal)
					}
					return nil
				},
			},
			{
				ID: "18.4-invite-notification-in-user2-inbox", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-4", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil); err != nil {
						return err
					}
					_, resp, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<CS:invite xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					t.ExpectMultistatus(resp)
					invite := normalizeWS(string(resp.Body))
					if !strings.Contains(invite, sharee) {
						t.Errorf("CS:invite property does not list sharee %q", sharee)
					}
					// Servers may share instantly (the sharee is mounted and
					// invite-accepted right away) or run the invitation process
					// (invite-noresponse, an invite-notification to answer).
					// Only the latter has a notification to inspect.
					if strings.Contains(invite, "invite-accepted") {
						return nil
					}
					notifHref, err := inviteNotificationHref(ctx, t, cal)
					if err != nil {
						return err
					}
					if notifHref == "" {
						t.Errorf("user2 notification collection has no CS:invite-notification for %s", cal)
						return nil
					}
					notifBody, err := inviteNotificationBody(ctx, t, notifHref)
					if err != nil {
						return err
					}
					folded := normalizeWS(notifBody)
					if !strings.Contains(folded, "invite-notification") {
						t.Errorf("notification %s is not a CS:invite-notification", notifHref)
					}
					if !strings.Contains(folded, "cal-18-4") {
						t.Errorf("CS:invite-notification does not name the shared collection cal-18-4")
					}
					return nil
				},
			},
			{
				ID: "18.5-invite-reply-in-owner-inbox", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-5", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil); err != nil {
						return err
					}
					// The CS:invite-reply notification only lands in the
					// owner's notification collection after the sharee
					// replies, so the sharee must accept the invite first.
					notifHref, err := inviteNotificationHref(ctx, t, cal)
					if err != nil {
						return err
					}
					if notifHref == "" {
						return nil
					}
					notifBody, err := inviteNotificationBody(ctx, t, notifHref)
					if err != nil {
						return err
					}
					home2, err := user2CalendarHome(ctx, t)
					if err != nil || home2 == "" {
						return err
					}
					if _, err := t.Client2.Do(ctx, client.Request{
						Method: "POST",
						Path:   home2,
						Body:   csInviteReplyBody(inviteUID(notifBody), "/"+cal, "accept"),
					}); err != nil {
						return err
					}
					notif, err := ownerNotificationURL(ctx, t)
					if err != nil {
						return err
					}
					if notif == "" {
						return nil
					}
					// invite-reply is a resourcetype of the notification
					// resource, so request D:resourcetype rather than a
					// (nonexistent) CS:invite-reply property.
					resp, err := t.Fixtures.Request(ctx, "PROPFIND", strings.TrimPrefix(notif, "/"), dav.PropfindBody(false,
						`<D:resourcetype xmlns:D="DAV:"/>`), map[string]string{"Depth": "1"})
					if err != nil {
						return err
					}
					t.ExpectStatus(resp.Status, 207)
					if !strings.Contains(normalizeWS(string(resp.Body)), "invite-reply") {
						t.Errorf("owner notification collection has no CS:invite-reply resource after sharee accepted")
					}
					return nil
				},
			},
			{
				ID: "18.6-invite-reply-accept-mounts", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-6", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil); err != nil {
						return err
					}
					notifHref, err := inviteNotificationHref(ctx, t, cal)
					if err != nil {
						return err
					}
					if notifHref == "" {
						return nil
					}
					notifBody, err := inviteNotificationBody(ctx, t, notifHref)
					if err != nil {
						return err
					}
					home2, err := user2CalendarHome(ctx, t)
					if err != nil || home2 == "" {
						return err
					}
					resp, err := t.Client2.Do(ctx, client.Request{
						Method: "POST",
						Path:   home2,
						Body:   csInviteReplyBody(inviteUID(notifBody), "/"+cal, "accept"),
					})
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("CS:invite-reply accept POST: status %d, want 2xx", resp.Status)
						return nil
					}
					// the shared collection must now appear in the sharee's home set
					pf, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    home2,
						Body:    dav.PropfindBody(false, "<D:resourcetype/>", "<D:displayname/>"),
						Headers: map[string]string{"Depth": "1"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(pf.Status, 207)
					ms, perr := dav.ParseMultistatus(pf.Body)
					if perr != nil {
						t.Errorf("parse: %v", perr)
						return nil
					}
					mounted := false
					for i := range ms.Responses {
						p := ms.Responses[i].Prop()
						if p != nil && p.HasResourcetype("calendar") && strings.TrimSpace(p.Displayname) == "cal-18-6" {
							mounted = true
						}
					}
					if !mounted {
						t.Errorf("shared collection cal-18-6 not mounted in sharee home set after accept")
					}
					return nil
				},
			},
			{
				ID: "18.7-invite-reply-decline-no-mount", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-7", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil); err != nil {
						return err
					}
					notifHref, err := inviteNotificationHref(ctx, t, cal)
					if err != nil {
						return err
					}
					if notifHref == "" {
						return nil
					}
					notifBody, err := inviteNotificationBody(ctx, t, notifHref)
					if err != nil {
						return err
					}
					home2, err := user2CalendarHome(ctx, t)
					if err != nil || home2 == "" {
						return err
					}
					resp, err := t.Client2.Do(ctx, client.Request{
						Method: "POST",
						Path:   home2,
						Body:   csInviteReplyBody(inviteUID(notifBody), "/"+cal, "decline"),
					})
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("CS:invite-reply decline POST: status %d, want 2xx", resp.Status)
						return nil
					}
					pf, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    home2,
						Body:    dav.PropfindBody(false, "<D:resourcetype/>", "<D:displayname/>"),
						Headers: map[string]string{"Depth": "1"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(pf.Status, 207)
					ms, perr := dav.ParseMultistatus(pf.Body)
					if perr != nil {
						t.Errorf("parse: %v", perr)
						return nil
					}
					for i := range ms.Responses {
						if p := ms.Responses[i].Prop(); p != nil && p.HasResourcetype("calendar") {
							if strings.Contains(ms.Responses[i].Href, "cal-18-7") {
								t.Errorf("declined share still mounted in sharee home: %s", ms.Responses[i].Href)
							}
						}
					}
					return nil
				},
			},
			{
				ID: "18.8-cs-share-by-non-owner-403", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-8", "VEVENT")
					// user2 (not the owner) attempts to share user1's calendar
					self, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					if self == "" {
						return nil
					}
					resp, err := t.Client2.Do(ctx, client.Request{
						Method: "POST",
						Path:   "/" + cal,
						Body:   csShareBody(self, "Self", "read-write"),
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 409)
					return nil
				},
			},
			{
				ID: "18.9-cs-share-unknown-sharee", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return csShareRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-9", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody("mailto:no-such-user@example.invalid", "Ghost", "read-write"), nil)
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 403, 409, 400)
					return nil
				},
			},
			{
				ID: "18.10-rw-sharee-put-vs-ro-sharee-put", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					evt := icalEvent("share-18-10@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "shared event")
					// read-write sharee may PUT
					calRW := mkCal(ctx, t, "cal-18-10-rw", "VEVENT")
					mountRW, err := csInviteAcceptShare(ctx, t, calRW, "cal-18-10-rw", "read-write")
					if err != nil {
						return err
					}
					if mountRW != "" {
						resp, err := t.Client2.Do(ctx, client.Request{
							Method:  "PUT",
							Path:    "/" + mountRW + "/e.ics",
							Body:    evt,
							Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
						})
						if err != nil {
							return err
						}
						if resp.Status < 200 || resp.Status >= 300 {
							t.Errorf("read-write sharee PUT into shared collection: status %d, want 2xx", resp.Status)
						}
					}
					// read-only sharee PUT must be refused
					calRO := mkCal(ctx, t, "cal-18-10-ro", "VEVENT")
					mountRO, err := csInviteAcceptShare(ctx, t, calRO, "cal-18-10-ro", "read")
					if err != nil {
						return err
					}
					if mountRO != "" {
						resp, err := t.Client2.Do(ctx, client.Request{
							Method:  "PUT",
							Path:    "/" + mountRO + "/e.ics",
							Body:    evt,
							Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
						})
						if err != nil {
							return err
						}
						if resp.Status == 201 || resp.Status == 200 || resp.Status == 204 {
							t.Errorf("read-only sharee PUT into shared collection accepted with %d, want 403", resp.Status)
						}
					}
					return nil
				},
			},
			{
				ID: "18.11-sharee-delete-mount-share-intact", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-11", "VEVENT")
					mount, err := csInviteAcceptShare(ctx, t, cal, "cal-18-11", "read-write")
					if err != nil {
						return err
					}
					if mount == "" {
						return nil
					}
					del, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: "/" + mount})
					if err != nil {
						return err
					}
					if del.Status != 204 && del.Status != 200 {
						t.Errorf("sharee DELETE of mount: status %d, want 204/200", del.Status)
					}
					// the share must still be listed for the owner
					ms, _, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<CS:invite xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					still := false
					for i := range ms.Responses {
						for _, ps := range ms.Responses[i].Propstats {
							if strings.Contains(ps.Status, "200") && strings.Contains(ps.Prop.InnerXML, "href") {
								still = true
							}
						}
					}
					if !still {
						t.Errorf("share disappeared from owner's CS:invite after sharee deleted the mount")
					}
					return nil
				},
			},
		},
	})
	r.Register(harness.Group{
		Name: "sharing-dav",
		Cases: []harness.Case{
			{
				ID: "18.12-share-resource-read-mount-uri", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersDAV(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-12", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "POST", cal, davShareBody(sharee, "read"), nil)
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("DAV:share-resource POST: status %d, want 2xx", resp.Status)
						return nil
					}
					home2, err := user2CalendarHome(ctx, t)
					if err != nil || home2 == "" {
						return err
					}
					pf, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    home2,
						Body:    dav.PropfindBody(false, "<D:resourcetype/>", "<D:share-resource-uri/>"),
						Headers: map[string]string{"Depth": "1"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatus(pf.Status, 207)
					folded := normalizeWS(string(pf.Body))
					if !strings.Contains(folded, "share-resource-uri") || !strings.Contains(folded, cal) {
						t.Errorf("sharee mount does not show DAV:share-resource-uri pointing at /%s", cal)
					}
					return nil
				},
			},
			{
				ID: "18.13-share-resource-read-write-put", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersDAV(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-13", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, davShareBody(sharee, "read-write"), nil); err != nil {
						return err
					}
					mount, err := davFindMount(ctx, t, cal)
					if err != nil {
						return err
					}
					if mount == "" {
						return nil
					}
					evt := icalEvent("share-18-13@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "via mount")
					resp, err := t.Client2.Do(ctx, client.Request{
						Method:  "PUT",
						Path:    "/" + mount + "/e.ics",
						Body:    evt,
						Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
					})
					if err != nil {
						return err
					}
					t.ExpectStatusIn(resp.Status, 200, 201, 204)
					return nil
				},
			},
			{
				ID: "18.14-share-resource-no-access-revokes", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersDAV(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return nil
					}
					cal := mkCal(ctx, t, "cal-18-14", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, davShareBody(sharee, "read-write"), nil); err != nil {
						return err
					}
					mount, err := davFindMount(ctx, t, cal)
					if err != nil {
						return err
					}
					if mount == "" {
						return nil
					}
					// revoke
					resp, err := t.Fixtures.Request(ctx, "POST", cal, davShareBody(sharee, "no-access"), nil)
					if err != nil {
						return err
					}
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("DAV:share-resource no-access POST: status %d, want 2xx", resp.Status)
						return nil
					}
					g, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: "/" + mount})
					if err != nil {
						return err
					}
					if g.Status == 200 || g.Status == 207 {
						t.Errorf("sharee still has access after no-access revocation: status %d", g.Status)
					}
					return nil
				},
			},
			{
				ID: "18.15-share-resource-malformed-400", Group: "sharing-dav", Kind: harness.Negative,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return davShareRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-15", "VEVENT")
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<?xml version="1.0"?><D:share-resource xmlns:D="DAV:"><D:sharee>`),
					} {
						resp, err := t.Fixtures.Request(ctx, "POST", cal, body, nil)
						if err != nil {
							return err
						}
						if resp.Status != 400 && resp.Status != 403 {
							t.Errorf("variant %d: status %d, want 400/403", i, resp.Status)
						}
					}
					return nil
				},
			},
		},
	})
}
