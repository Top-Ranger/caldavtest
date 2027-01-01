package groups

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
	"caldavtest/internal/ical"
)

const csNS = "http://calendarserver.org/ns/"

func sharingUnsupported(reason string) error {
	return fmt.Errorf("%s: %w", reason, fixtures.ErrUnsupported)
}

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
func threeUsersCS(f *discovery.Features) bool {
	return twoUsersCS(f) && f.HasThirdUser
}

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

func user2CalendarCollections(ctx context.Context, t *harness.T, home string) (map[string]bool, error) {
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    home,
		Body:    dav.PropfindBody(false, "<D:resourcetype/>"),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return nil, err
	}
	if resp.Status != 207 {
		return nil, fmt.Errorf("sharee home PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return nil, err
	}
	collections := map[string]bool{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		if strictXMLFirst(resourcetype, caldavNamespace, "calendar") == nil {
			continue
		}
		href := strictHrefPath(collectionHref(response))
		if href == "" {
			t.Errorf("sharee calendar collection has an empty href")
			continue
		}
		if collections[href] {
			t.Errorf("sharee home returned duplicate calendar href %s", href)
		}
		collections[href] = true
	}
	return collections, nil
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
func csInviteReplyBody(sharee, uid, hosturl, action string) []byte {
	a := `<CS:invite-accepted/>`
	if action == "decline" {
		a = `<CS:invite-declined/>`
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` +
		`<CS:invite-reply xmlns:CS="` + csNS + `" xmlns:D="DAV:">` +
		`<D:href>` + sharee + `</D:href>` +
		a +
		`<CS:hosturl><D:href>` + hosturl + `</D:href></CS:hosturl>` +
		`<CS:in-reply-to>` + uid + `</CS:in-reply-to>` +
		`</CS:invite-reply>`)
}

func csSharedAsHref(t *harness.T, resp *client.Response) string {
	strictNoteStatus(t, "CS:invite-reply accept", resp)
	if resp.Status < 200 || resp.Status >= 300 {
		t.Errorf("CS:invite-reply accept returned HTTP %d, want success", resp.Status)
		return ""
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("CS:invite-reply accept returned malformed XML: %v", err)
		return ""
	}
	if root == nil || root.Name.Space != calendarserverNS || root.Name.Local != "shared-as" {
		t.Errorf("CS:invite-reply accept root is not CS:shared-as")
		return ""
	}
	hrefs := strictXMLChildren(root, davNamespace, "href")
	if len(hrefs) != 1 || strictXMLText(hrefs[0]) == "" {
		t.Errorf("CS:shared-as must contain exactly one nonempty DAV:href; got %d href elements", len(hrefs))
		return ""
	}
	return strictXMLText(hrefs[0])
}

func sharingMountHref(t *harness.T, label, home, href string) (string, bool) {
	root, rootErr := url.Parse(t.Client2.Root())
	homeRef, homeErr := url.Parse(strings.TrimSpace(home))
	reference, refErr := url.Parse(strings.TrimSpace(href))
	if rootErr != nil || homeErr != nil || refErr != nil || root.Scheme == "" || root.Host == "" {
		t.Errorf("%s: invalid calendar home or mount href", label)
		return "", false
	}
	homeURL := root.ResolveReference(homeRef)
	target := homeURL.ResolveReference(reference)
	port := func(u *url.URL) string {
		if u.Port() != "" {
			return u.Port()
		}
		if strings.EqualFold(u.Scheme, "https") {
			return "443"
		}
		return "80"
	}
	sameOrigin := func(u *url.URL) bool {
		return strings.EqualFold(u.Scheme, root.Scheme) && strings.EqualFold(u.Hostname(), root.Hostname()) && port(u) == port(root)
	}
	if !sameOrigin(homeURL) || !sameOrigin(target) || target.User != nil || target.Fragment != "" {
		t.Errorf("%s: cross-origin or invalid mount href; refusing to follow it", label)
		return "", false
	}
	homePath := strings.TrimSuffix(homeURL.EscapedPath(), "/")
	targetPath := target.EscapedPath()
	if homePath != "" && targetPath != homePath && !strings.HasPrefix(targetPath, homePath+"/") {
		t.Errorf("%s: mount href is outside the sharee calendar home; refusing to follow it", label)
		return "", false
	}
	return target.String(), true
}

func csExistingShareMount(ctx context.Context, t *harness.T, cal, home string, baseline map[string]bool) (string, error) {
	homePath, err := strictSharingResolvePath(t.Client2, "/", home)
	if err != nil {
		return "", err
	}
	ownerPath, err := strictSharingResolvePath(t.Client, "/", "/"+cal)
	if err != nil {
		return "", err
	}
	resp, err := t.Client2.Do(ctx, client.Request{
		Method: "PROPFIND", Path: homePath,
		Body:    dav.PropfindBody(false, "<D:resourcetype/>", `<CS:shared-url xmlns:CS="`+csNS+`"/>`),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		return "", fmt.Errorf("sharee home PROPFIND for instant share returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", err
	}
	var matches, weakMatches []string
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		if strictXMLFirst(resourcetype, caldavNamespace, "calendar") == nil {
			continue
		}
		href := strings.TrimSpace(strictXMLText(strictXMLFirst(response, davNamespace, "href")))
		if href == "" {
			return "", fmt.Errorf("sharee home returned an empty href")
		}
		candidatePath, err := strictSharingResolvePath(t.Client2, homePath, href)
		if err != nil {
			return "", err
		}
		urlMatch := false
		sharedURL := strictXMLProperty(response, calendarserverNS, "shared-url", 200)
		hrefs := strictXMLChildren(sharedURL, davNamespace, "href")
		if len(hrefs) == 1 {
			resolved, err := strictSharingResolvePath(t.Client2, candidatePath, strictXMLText(hrefs[0]))
			if err != nil {
				return "", err
			}
			urlMatch = strictSharingClientOriginsEqual(t) && strictHrefPath(resolved) == strictHrefPath(ownerPath)
		}
		sharedMarker := strictXMLFirst(resourcetype, calendarserverNS, "shared") != nil
		weakMatch := baseline != nil && sharedMarker && !baseline[candidatePath]
		if !urlMatch && !weakMatch {
			continue
		}
		mount, ok := sharingMountHref(t, "instant share mount", home, href)
		if !ok {
			return "", nil
		}
		if urlMatch {
			matches = append(matches, mount)
		} else {
			weakMatches = append(weakMatches, mount)
		}
	}
	if len(matches) == 0 {
		matches = weakMatches
	}
	if len(matches) != 1 {
		t.Errorf("instant share for %s has %d matching mounts, want one", cal, len(matches))
		return "", nil
	}
	return matches[0], nil
}

// csInviteAcceptShare shares cal with user2 at the given mode, accepts the
// invitation when required, and returns the mounted collection href.
func csInviteAcceptShare(ctx context.Context, t *harness.T, cal, mode string) (string, error) {
	sharee, err := user2Mailto(ctx, t)
	if err != nil {
		return "", err
	}
	if sharee == "" {
		return "", sharingUnsupported("second user has no calendar user address")
	}
	baselineHome, baselineHomeErr := user2CalendarHome(ctx, t)
	var baseline map[string]bool
	var baselineErr error
	if baselineHomeErr == nil && baselineHome != "" {
		baseline, baselineErr = strictSharingHomeBaseline(ctx, t, baselineHome)
	}
	if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", mode), nil); err != nil {
		return "", err
	}
	status, access, found, err := csInviteUserState(ctx, t, cal, sharee)
	if err != nil {
		return "", err
	}
	if found && status == "invite-accepted" {
		if access != mode {
			t.Errorf("instant share access = %q, want %q", access, mode)
		}
		t.Notef("server accepted the share immediately; invite-reply POST was not applicable")
		home2, err := user2CalendarHome(ctx, t)
		if err != nil {
			return "", err
		}
		if home2 == "" {
			return "", sharingUnsupported("second user has no calendar home")
		}
		if baselineHomeErr != nil {
			t.Notef("instant share pre-share home discovery was unavailable: %v", baselineHomeErr)
		}
		if baselineErr != nil {
			t.Notef("instant share pre-share baseline was unavailable; only CS:shared-url matching can be used: %v", baselineErr)
		}
		return csExistingShareMount(ctx, t, cal, home2, baseline)
	}
	notifHref, err := inviteNotificationHref(ctx, t, cal)
	if err != nil {
		return "", err
	}
	if notifHref == "" {
		t.Errorf("user2 notification collection has no required CS:invite-notification for %s", cal)
		return "", nil
	}
	notifBody, err := inviteNotificationBody(ctx, t, notifHref)
	if err != nil {
		return "", err
	}
	home2, err := user2CalendarHome(ctx, t)
	if err != nil {
		return "", err
	}
	if home2 == "" {
		return "", sharingUnsupported("second user has no calendar home")
	}
	acceptResp, err := t.Client2.Do(ctx, client.Request{
		Method: "POST",
		Path:   home2,
		Body:   csInviteReplyBody(sharee, inviteUID(notifBody), "/"+cal, "accept"),
	})
	if err != nil {
		return "", err
	}
	sharedAs := csSharedAsHref(t, acceptResp)
	if sharedAs == "" {
		return "", nil
	}
	validatedSharedAs, ok := sharingMountHref(t, "CS:shared-as", home2, sharedAs)
	if !ok {
		return "", nil
	}
	sharedAs = validatedSharedAs
	resp, err := t.Client2.Do(ctx, client.Request{
		Method:  "PROPFIND",
		Path:    home2,
		Body:    dav.PropfindBody(false, "<D:resourcetype/>"),
		Headers: map[string]string{"Depth": "1"},
	})
	if err != nil {
		return "", err
	}
	if resp.Status != 207 {
		t.Errorf("sharee home PROPFIND after accept returned HTTP %d", resp.Status)
		return "", nil
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", err
	}
	mount := strictXMLResponse(root, sharedAs)
	if mount == nil {
		t.Errorf("CS:shared-as href %s is absent from the sharee home", sharedAs)
		return "", nil
	}
	resourcetype := strictXMLProperty(mount, davNamespace, "resourcetype", 200)
	if strictXMLFirst(resourcetype, caldavNamespace, "calendar") == nil {
		t.Errorf("CS:shared-as href %s is not a calendar collection", sharedAs)
	}
	return sharedAs, nil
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

func davShareResource(ctx context.Context, t *harness.T, cal, sharee, access string) (bool, error) {
	resp, err := t.Fixtures.Request(ctx, "POST", cal, davShareBody(sharee, access), map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
	if err != nil {
		return false, err
	}
	if !strictExpectStatus(t, "DAV:share-resource POST", resp, 204) {
		return false, nil
	}
	if len(resp.Body) != 0 {
		t.Errorf("DAV:share-resource 204 response contains %d body bytes", len(resp.Body))
		return false, nil
	}
	return true, nil
}

func davShareeState(ctx context.Context, t *harness.T, cal, sharee string) (string, string, bool, error) {
	_, resp, err := t.Fixtures.Propfind(ctx, cal, "0", false, "<D:invite/>")
	if err != nil {
		return "", "", false, err
	}
	if resp.Status != 207 {
		return "", "", false, fmt.Errorf("DAV:invite PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", "", false, err
	}
	invite := strictXMLProperty(strictXMLResponse(root, cal), davNamespace, "invite", 200)
	if invite == nil {
		return "", "", false, nil
	}
	status, access, found := "", "", false
	for _, candidate := range strictXMLChildren(invite, davNamespace, "sharee") {
		hrefs := strictXMLChildren(candidate, davNamespace, "href")
		if len(hrefs) != 1 {
			t.Errorf("DAV:invite sharee has %d hrefs, want exactly 1", len(hrefs))
			continue
		}
		if !strictSameHref(strictXMLText(hrefs[0]), sharee) {
			continue
		}
		if found {
			t.Errorf("DAV:invite contains duplicate sharee %s", sharee)
			continue
		}
		found = true
		for _, child := range candidate.Children {
			if child.Name.Space != davNamespace {
				continue
			}
			switch child.Name.Local {
			case "invite-accepted", "invite-declined", "invite-invalid", "invite-noresponse":
				if status != "" {
					t.Errorf("DAV:invite sharee %s has multiple status values", sharee)
				}
				status = child.Name.Local
			}
		}
		accessNode := strictXMLFirst(candidate, davNamespace, "share-access")
		accessValues := strictXMLChildren(accessNode, davNamespace, "read")
		accessValues = append(accessValues, strictXMLChildren(accessNode, davNamespace, "read-write")...)
		accessValues = append(accessValues, strictXMLChildren(accessNode, davNamespace, "shared-owner")...)
		if len(accessValues) != 1 || len(accessNode.Children) != 1 {
			t.Errorf("DAV:invite sharee %s has an invalid DAV:share-access shape", sharee)
		} else {
			access = accessValues[0].Name.Local
		}
	}
	if found && status == "" {
		t.Errorf("DAV:invite sharee %s has no invitation status", sharee)
	}
	return status, access, found, nil
}

func davFindMount(ctx context.Context, t *harness.T, origPath string) (string, error) {
	home2, err := user2CalendarHome(ctx, t)
	if err != nil {
		return "", err
	}
	if home2 == "" {
		return "", sharingUnsupported("second user has no calendar home")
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
		return "", fmt.Errorf("sharee home PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", err
	}
	expected, valid := strictHTTPURL(t.Client.Root() + "/" + origPath)
	if !valid {
		return "", fmt.Errorf("invalid original resource URL")
	}
	mount := ""
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
		if strictXMLFirst(resourcetype, davNamespace, "collection") == nil {
			continue
		}
		shareURI := strictXMLProperty(response, davNamespace, "share-resource-uri", 200)
		hrefs := strictXMLChildren(shareURI, davNamespace, "href")
		if len(hrefs) == 0 {
			continue
		}
		if len(hrefs) != 1 {
			t.Errorf("DAV:share-resource-uri contains %d hrefs, want exactly 1", len(hrefs))
			continue
		}
		value := strictXMLText(hrefs[0])
		canonical, ok := strictHTTPURL(value)
		if !ok {
			t.Notef("DAV:share-resource-uri profile uses a non-HTTP identifier; mount matching skipped")
			continue
		}
		if canonical != expected {
			continue
		}
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		if href == "" {
			t.Errorf("matching share mount has an empty response href")
			continue
		}
		validatedMount, validMount := sharingMountHref(t, "DAV:share-resource mount", home2, href)
		if !validMount {
			continue
		}
		if mount != "" {
			t.Errorf("multiple mounts identify original resource %s", origPath)
			continue
		}
		mount = validatedMount
	}
	return mount, nil
}

func csUnknownPrincipal(t *harness.T) string {
	principal := strings.TrimSuffix(t.Feats.CurrentPrincipal, "/")
	parent := principal
	if index := strings.LastIndex(parent, "/"); index >= 0 {
		parent = parent[:index+1]
	}
	if parent == "" {
		parent = "/"
	}
	unknown := parent + t.Fixtures.Path("unknown-sharee") + "/"
	if strings.HasPrefix(unknown, "/") {
		return strings.TrimSuffix(t.Client.Root(), "/") + unknown
	}
	return unknown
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

func csInviteUserState(ctx context.Context, t *harness.T, cal, sharee string) (string, string, bool, error) {
	_, resp, err := t.Fixtures.Propfind(ctx, cal, "0", false, `<CS:invite xmlns:CS="`+csNS+`"/>`)
	if err != nil {
		return "", "", false, err
	}
	if resp.Status != 207 {
		return "", "", false, fmt.Errorf("CS:invite PROPFIND returned HTTP %d", resp.Status)
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		return "", "", false, err
	}
	invite := strictXMLProperty(strictXMLResponse(root, cal), calendarserverNS, "invite", 200)
	if invite == nil {
		return "", "", false, nil
	}
	status, access, found := "", "", false
	for _, candidate := range strictXMLChildren(invite, calendarserverNS, "user") {
		hrefs := strictXMLChildren(candidate, davNamespace, "href")
		if len(hrefs) != 1 {
			t.Errorf("CS:invite user has %d hrefs, want exactly 1", len(hrefs))
			continue
		}
		if !strictSameHref(strictXMLText(hrefs[0]), sharee) {
			continue
		}
		if found {
			t.Errorf("CS:invite contains duplicate user %s", sharee)
			continue
		}
		found = true
		for _, child := range candidate.Children {
			if child.Name.Space != calendarserverNS {
				continue
			}
			switch child.Name.Local {
			case "invite-noresponse", "invite-accepted", "invite-declined", "invite-invalid":
				if status != "" {
					t.Errorf("CS:invite user %s has multiple status values", sharee)
				}
				status = child.Name.Local
			}
		}
		accessNode := strictXMLFirst(candidate, calendarserverNS, "access")
		accessValues := strictXMLChildren(accessNode, calendarserverNS, "read")
		accessValues = append(accessValues, strictXMLChildren(accessNode, calendarserverNS, "read-write")...)
		if len(accessValues) != 1 || len(accessNode.Children) != 1 {
			t.Errorf("CS:invite user %s has an invalid CS:access shape", sharee)
		} else {
			access = accessValues[0].Name.Local
		}
	}
	if found && status == "" {
		t.Errorf("CS:invite user %s has no invitation status", sharee)
	}
	return status, access, found, nil
}

func csInviteStatusUpdated(status string) bool {
	switch status {
	case "invite-noresponse", "invite-declined", "invite-invalid":
		return true
	default:
		return false
	}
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
					principal := ownPrincipal(t)
					options, err := t.Fixtures.Request(ctx, "OPTIONS", strings.TrimPrefix(principal, "/"), nil, nil)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "sharing OPTIONS", options, 200, 204)
					if !strictHeaderToken(options.Headers, "DAV", "calendarserver-sharing") {
						t.Errorf("sharing principal OPTIONS omitted DAV:calendarserver-sharing")
					}
					ms, resp, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(principal, "/"), "0", false,
						`<CS:notification-URL xmlns:CS="`+csNS+`"/>`)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "notification-URL PROPFIND", resp, 207)
					r := strictResponse(t, ms, principal, "notification-URL PROPFIND")
					ps := strictPropstat(r, calendarserverNS, "notification-URL", 200)
					if ps == nil {
						if strictPropstat(r, calendarserverNS, "notification-URL", 404) != nil {
							t.Notef("notification profile is not advertised for this principal")
							return nil
						}
						t.Errorf("principal omitted CS:notification-URL or returned an invalid propstat")
						return nil
					}
					root, err := strictParseXML(resp.Body)
					if err != nil {
						t.Errorf("notification-URL PROPFIND returned malformed XML: %v", err)
						return nil
					}
					property := strictXMLProperty(strictXMLResponse(root, principal), calendarserverNS, "notification-URL", 200)
					hrefs := strictXMLChildren(property, davNamespace, "href")
					if len(hrefs) != 1 {
						t.Errorf("CS:notification-URL contains %d hrefs, want exactly 1", len(hrefs))
						return nil
					}
					notificationURL, err := strictEntryPointResponseHref(t.Client, resp, hrefs[0])
					if err != nil {
						t.Errorf("CS:notification-URL is not a valid same-origin URI reference: %v", err)
						return nil
					}
					collectionResp, err := t.Fixtures.Request(ctx, "PROPFIND", notificationURL, propfindProps("<D:resourcetype/>"), map[string]string{"Depth": "0"})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "notification collection PROPFIND", collectionResp, 207)
					collectionRoot, err := strictParseXML(collectionResp.Body)
					if err != nil {
						t.Errorf("notification collection returned malformed XML: %v", err)
						return nil
					}
					resourcetype := strictXMLProperty(strictXMLResponse(collectionRoot, notificationURL), davNamespace, "resourcetype", 200)
					if strictXMLFirst(resourcetype, davNamespace, "collection") == nil {
						t.Errorf("notification-URL does not identify a DAV:collection")
					}
					singular := strictXMLFirst(resourcetype, calendarserverNS, "notification")
					plural := strictXMLFirst(resourcetype, calendarserverNS, "notifications")
					if singular == nil && plural == nil {
						t.Errorf("notification collection lacks the CS:notification(s) resourcetype marker")
					} else if singular != nil && plural != nil {
						t.Notef("server exposes both sides of the CS:notification/CS:notifications specification conflict")
					} else if singular != nil {
						t.Notef("notification resourcetype profile: CS:notification")
					} else {
						t.Notef("notification resourcetype profile: CS:notifications")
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
						return sharingUnsupported("second user has no calendar user address or principal")
					}
					cal := mkCal(ctx, t, "cal-18-2", "VEVENT")
					resp, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil)
					if err != nil {
						return err
					}
					strictNoteStatus(t, "CS:share POST", resp)
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("CS:share POST returned HTTP %d, want success", resp.Status)
						return nil
					}
					status, access, found, err := csInviteUserState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if !found {
						t.Errorf("CS:invite property does not list sharee %q", sharee)
					} else if access != "read-write" {
						t.Errorf("CS:invite access = %q, want read-write", access)
					} else if status != "invite-noresponse" && status != "invite-accepted" {
						t.Errorf("new CS:invite has unexpected status %q", status)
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
						return sharingUnsupported("second user has no calendar user address or principal")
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
						return sharingUnsupported("second user has no calendar user address or principal")
					}
					cal := mkCal(ctx, t, "cal-18-5", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil); err != nil {
						return err
					}
					inviteStatus, _, inviteFound, err := csInviteUserState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if inviteFound && inviteStatus == "invite-accepted" {
						return harness.NotApplicablef("server accepted the share immediately, so no invite-reply notification exists")
					}
					// The CS:invite-reply notification only lands in the
					// owner's notification collection after the sharee
					// replies, so the sharee must accept the invite first.
					notifHref, err := inviteNotificationHref(ctx, t, cal)
					if err != nil {
						return err
					}
					if notifHref == "" {
						t.Errorf("user2 notification collection has no required CS:invite-notification for %s", cal)
						return nil
					}
					notifBody, err := inviteNotificationBody(ctx, t, notifHref)
					if err != nil {
						return err
					}
					home2, err := user2CalendarHome(ctx, t)
					if err != nil {
						return err
					}
					if home2 == "" {
						return sharingUnsupported("second user has no calendar home")
					}
					acceptResp, err := t.Client2.Do(ctx, client.Request{
						Method: "POST",
						Path:   home2,
						Body:   csInviteReplyBody(sharee, inviteUID(notifBody), "/"+cal, "accept"),
					})
					if err != nil {
						return err
					}
					if csSharedAsHref(t, acceptResp) == "" {
						return nil
					}
					notif, err := ownerNotificationURL(ctx, t)
					if err != nil {
						return err
					}
					if notif == "" {
						t.Notef("SHOULD: owner notification collection is unavailable for invite-reply observation")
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
					strictExpectStatus(t, "owner notification collection after accept", resp, 207)
					root, err := strictParseXML(resp.Body)
					if err != nil {
						t.Errorf("owner notification collection returned malformed XML: %v", err)
						return nil
					}
					found := false
					for _, response := range strictXMLChildren(root, davNamespace, "response") {
						resourcetype := strictXMLProperty(response, davNamespace, "resourcetype", 200)
						if strictXMLFirst(resourcetype, calendarserverNS, "invite-reply") != nil {
							found = true
						}
					}
					if !found {
						t.Notef("SHOULD: owner notification collection has no CS:invite-reply resource after sharee accepted")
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
						return sharingUnsupported("second user has no calendar user address or principal")
					}
					cal := mkCal(ctx, t, "cal-18-6", "VEVENT")
					sharedAs, err := csInviteAcceptShare(ctx, t, cal, "read-write")
					if err != nil {
						return err
					}
					if sharedAs == "" {
						return nil
					}
					transpResp, err := t.Client2.Do(ctx, client.Request{
						Method:  "PROPFIND",
						Path:    sharedAs,
						Body:    dav.PropfindBody(false, `<C:schedule-calendar-transp xmlns:C="urn:ietf:params:xml:ns:caldav"/>`),
						Headers: map[string]string{"Depth": "0"},
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "accepted share transparency PROPFIND", transpResp, 207)
					transpRoot, err := strictParseXML(transpResp.Body)
					if err != nil {
						t.Errorf("accepted share transparency response returned malformed XML: %v", err)
					} else if transp := strictXMLProperty(strictXMLResponse(transpRoot, sharedAs), caldavNamespace, "schedule-calendar-transp", 200); transp == nil || strictXMLText(transp) != "transparent" {
						t.Notef("SHOULD: newly accepted share did not set schedule-calendar-transp to transparent")
					}
					status, access, found, err := csInviteUserState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if !found || status != "invite-accepted" || access != "read-write" {
						t.Errorf("owner invite after accept: found=%v status=%q access=%q", found, status, access)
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
						return sharingUnsupported("second user has no calendar user address or principal")
					}
					cal := mkCal(ctx, t, "cal-18-7", "VEVENT")
					if _, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(sharee, "Sharee", "read-write"), nil); err != nil {
						return err
					}
					inviteStatus, _, inviteFound, err := csInviteUserState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if inviteFound && inviteStatus == "invite-accepted" {
						return harness.NotApplicablef("server accepted the share immediately, so decline reply is not applicable")
					}
					notifHref, err := inviteNotificationHref(ctx, t, cal)
					if err != nil {
						return err
					}
					if notifHref == "" {
						t.Errorf("user2 notification collection has no required CS:invite-notification for %s", cal)
						return nil
					}
					notifBody, err := inviteNotificationBody(ctx, t, notifHref)
					if err != nil {
						return err
					}
					home2, err := user2CalendarHome(ctx, t)
					if err != nil {
						return err
					}
					if home2 == "" {
						return sharingUnsupported("second user has no calendar home")
					}
					before, err := user2CalendarCollections(ctx, t, home2)
					if err != nil {
						return err
					}
					resp, err := t.Client2.Do(ctx, client.Request{
						Method: "POST",
						Path:   home2,
						Body:   csInviteReplyBody(sharee, inviteUID(notifBody), "/"+cal, "decline"),
					})
					if err != nil {
						return err
					}
					strictNoteStatus(t, "CS:invite-reply decline", resp)
					if resp.Status < 200 || resp.Status >= 300 {
						t.Errorf("CS:invite-reply decline returned HTTP %d, want success", resp.Status)
						return nil
					}
					after, err := user2CalendarCollections(ctx, t, home2)
					if err != nil {
						return err
					}
					for href := range after {
						if !before[href] {
							t.Errorf("declined share created a new calendar mount: %s", href)
						}
					}
					status, _, found, err := csInviteUserState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if !found || status != "invite-declined" {
						t.Errorf("owner invite after decline: found=%v status=%q", found, status)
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
					strictNon2xx(t, "CS:share by non-owner", resp)
					_, _, found, err := csInviteUserState(ctx, t, cal, self)
					if err != nil {
						return err
					}
					if found {
						t.Errorf("non-owner share created an invite for %s", self)
					}
					return nil
				},
			},
			{
				ID: "18.9-cs-share-unknown-sharee", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool {
					return csShareRequired(f) && calRequired(f) && f.CurrentPrincipal != ""
				},
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-9", "VEVENT")
					unknown := csUnknownPrincipal(t)
					resp, err := t.Fixtures.Request(ctx, "POST", cal, csShareBody(unknown, "Ghost", "read-write"), nil)
					if err != nil {
						return err
					}
					strictNon2xx(t, "CS:share with unknown sharee", resp)
					_, _, found, err := csInviteUserState(ctx, t, cal, unknown)
					if err != nil {
						return err
					}
					if found {
						t.Errorf("unknown sharee received an invite")
					}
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
					mountRW, err := csInviteAcceptShare(ctx, t, calRW, "read-write")
					if err != nil {
						return err
					}
					if mountRW != "" {
						resp, err := t.Client2.Do(ctx, client.Request{
							Method:  "PUT",
							Path:    mountRW + "/e.ics",
							Body:    evt,
							Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
						})
						if err != nil {
							return err
						}
						strictExpectStatus(t, "read-write sharee PUT into shared collection", resp, 200, 201, 204)
						ownerGet, err := t.Fixtures.GET(ctx, calRW+"/e.ics")
						if err != nil {
							return err
						}
						strictExpectStatus(t, "owner copy after read-write sharee PUT", ownerGet, 200)
						if !ical.EqualUnordered(ownerGet.Body, evt) {
							t.Errorf("read-write sharee PUT did not update the owner's calendar data")
						}
					}
					// read-only sharee PUT must be refused
					calRO := mkCal(ctx, t, "cal-18-10-ro", "VEVENT")
					mountRO, err := csInviteAcceptShare(ctx, t, calRO, "read")
					if err != nil {
						return err
					}
					if mountRO != "" {
						resp, err := t.Client2.Do(ctx, client.Request{
							Method:  "PUT",
							Path:    mountRO + "/e.ics",
							Body:    evt,
							Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
						})
						if err != nil {
							return err
						}
						strictNon2xx(t, "read-only sharee PUT into shared collection", resp)
						ownerGet, err := t.Fixtures.GET(ctx, calRO+"/e.ics")
						if err != nil {
							return err
						}
						t.ExpectStatus(ownerGet.Status, 404)
					}
					return nil
				},
			},
			{
				ID: "18.11-sharee-delete-mount-share-intact", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-11", "VEVENT")
					original := icalEvent("share-18-11@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "owner data")
					obj := cal + "/original.ics"
					if err := t.Fixtures.PUT(ctx, obj, "text/calendar; charset=utf-8", original); err != nil {
						return err
					}
					mount, err := csInviteAcceptShare(ctx, t, cal, "read-write")
					if err != nil {
						return err
					}
					if mount == "" {
						return nil
					}
					del, err := t.Client2.Do(ctx, client.Request{Method: "DELETE", Path: mount})
					if err != nil {
						return err
					}
					if del.Status != 204 && del.Status != 200 {
						t.Errorf("sharee DELETE of mount: status %d, want 204/200", del.Status)
					}
					sharee, err := user2Mailto(ctx, t)
					if err != nil {
						return err
					}
					status, access, found, err := csInviteUserState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if !found {
						t.Errorf("share disappeared from owner's CS:invite after sharee deleted the mount")
					} else {
						t.Notef("owner invite status after sharee mount DELETE: %s", status)
						if status != "" && !csInviteStatusUpdated(status) {
							t.Errorf("owner invite status after mount DELETE = %q, want a changed recognized status", status)
						}
						if access != "read-write" {
							t.Errorf("owner invite access after mount DELETE = %q, want read-write", access)
						}
					}
					get, err := t.Fixtures.GET(ctx, obj)
					if err != nil {
						return err
					}
					strictExpectStatus(t, "owner object after sharee mount DELETE", get, 200)
					if !ical.EqualUnordered(get.Body, original) {
						t.Errorf("sharee mount DELETE changed the owner's calendar data")
					}
					return nil
				},
			},
			{
				ID: "19h.2-notification-type-agreement", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingNotificationRun,
			},
			{
				ID: "19h.3-notification-protection", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictNotificationProtectionRun,
			},
			{
				ID: "19h.4-sharing-property-matrix", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingPropertyMatrixRun,
			},
			{
				ID: "19h.4a-protected-property-matrix", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingProtectionRun,
			},
			{
				ID: "19h.4b-copy-move-property-matrix", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingTransferRun,
			},
			{
				ID: "19h.5a-sharee-notification-matrix", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return threeUsersCS(f) && calRequired(f) },
				Run: strictShareeNotificationsRun,
			},
			{
				ID: "19h.6-malformed-share-reply-matrix", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return threeUsersCS(f) && calRequired(f) },
				Run: strictShareeInvalidRun,
			},
			{
				ID: "19h.7-owner-unsharing-matrix", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return threeUsersCS(f) && calRequired(f) },
				Run: strictShareeUnsharingRun,
			},
			{
				ID: "19h.8-per-user-property-matrix", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingPerUserRun,
			},
			{
				ID: "19h.8a-cross-user-isolation-matrix", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingIsolationRun,
			},
			{
				ID: "19h.9-per-user-calendar-data", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingCalendarDataRun,
			},
			{
				ID: "19h.9a-scheduling-restrictions", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingSchedulingRun,
			},
			{
				ID: "19h.9b-attendee-changes", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingAttendeeRun,
			},
			{
				ID: "19h.9c-shared-data-changes", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingDataRun,
			},
			{
				ID: "19h.9d-readonly-shared-data", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingReadonlyRun,
			},
			{
				ID: "19h.10-share-without-capability", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingCapabilityRun,
			},
			{
				ID: "19h.11-per-user-notify-changes", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingNotifyRun,
			},
			{
				ID: "19h.11a-self-change-suppression", Group: "sharing-cs", Kind: harness.Negative,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingSelfNotifyRun,
			},
			{
				ID: "19h.12-resource-change-documents", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingResourceChangeRun,
			},
			{
				ID: "19h.12a-system-quota-unknown", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictNotificationStatusRun,
			},
			{
				ID: "19h.12b-recurrence-change-matrix", Group: "sharing-cs", Kind: harness.Positive,
				Requires: []string{"calendarserver-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersCS(f) && calRequired(f) },
				Run: strictSharingRecurrenceRun,
			},
		},
	})
	r.Register(harness.Group{
		Name: "sharing-dav",
		Cases: []harness.Case{
			{
				ID: "19l.1-sharing-capability-discovery", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingDiscoveryRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, or current principal not advertised",
				Run:        strictResourceSharingDiscoveryRun,
			},
			{
				ID: "19l.2-sharing-without-privilege", Group: "sharing-dav", Kind: harness.Negative,
				Requires: []string{"resource-sharing", "calendar-access", "acl"}, RequiresFunc: strictResourceSharingEnforcementRequired,
				SkipDetail: "resource-sharing, calendar access/home, ACL, second user, third user, or current principal not advertised",
				Run:        strictResourceSharingEnforcementRun,
			},
			{
				ID: "19l.3-multiple-sharee-mutations", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access", "acl"}, RequiresFunc: strictResourceSharingMutationRequired,
				SkipDetail: "resource-sharing, calendar access/home, ACL, second user, third user, or current principal not advertised",
				Run:        strictResourceSharingMutationRun,
			},
			{
				ID: "19l.3a-instant-sharing-access", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingInstantRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, or current principal not advertised",
				Run:        strictResourceSharingInstantRun,
			},
			{
				ID: "19l.4-invalid-share-requests", Group: "sharing-dav", Kind: harness.Negative,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingInvalidRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, third user, or current principal not advertised",
				Run:        strictResourceSharingInvalidRun,
			},
			{
				ID: "19l.5-invitation-update-notifications", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingInviteRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, or a discoverable sharee notification collection not advertised",
				Run:        strictResourceSharingInviteRun,
			},
			{
				ID: "19l.6-accept-reply-owner-state", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingAcceptRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, or a discoverable sharee notification collection not advertised",
				Run:        strictResourceSharingAcceptRun,
			},
			{
				ID: "19l.6a-invalid-accept-replies", Group: "sharing-dav", Kind: harness.Negative,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingAcceptRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, or a discoverable sharee notification collection not advertised",
				Run:        strictResourceSharingAcceptInvalidRun,
			},
			{
				ID: "19l.7-decline-silent-invitation-delete", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingAcceptRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, or a discoverable sharee notification collection not advertised",
				Run:        strictResourceSharingDeclineRun,
			},
			{
				ID: "19l.8-shared-access-per-instance-properties", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingAccessRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, or current principal not advertised; invitation reply target or designated per-instance property profile unavailable",
				Run:        strictResourceSharingAccessRun,
			},
			{
				ID: "19l.8a-instance-sharing-roles", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access", "acl"}, RequiresFunc: strictResourceSharingRoleRequired,
				SkipDetail: "resource-sharing, calendar access/home, ACL, second user, or current principal not advertised; direct cross-access prerequisites unavailable",
				Run:        strictResourceSharingRoleRun,
			},
			{
				ID: "19l.9-sharing-property-transfers", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingTransferRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, or an invitation reply target not advertised",
				Run:        strictResourceSharingTransferRun,
			},
			{
				ID: "19l.9a-protected-sharing-properties", Group: "sharing-dav", Kind: harness.Negative,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingProtectionRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, or an invitation reply target not advertised",
				Run:        strictResourceSharingProtectionRun,
			},
			{
				ID: "19l.10-sharee-mount-deletion", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingDeletionRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, or an invitation reply target not advertised",
				Run:        strictResourceSharingDeletionRun,
			},
			{
				ID: "19l.10a-revocation-access-denial", Group: "sharing-dav", Kind: harness.Negative,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: strictResourceSharingRevocationRequired,
				SkipDetail: "resource-sharing, calendar access/home, second user, current principal, an invitation reply target, or a no-direct-access precondition not advertised",
				Run:        strictResourceSharingRevocationRun,
			},
			{
				ID: "18.12-share-resource-read-mount-uri", Group: "sharing-dav", Kind: harness.Positive,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return twoUsersDAV(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					sharee, err := user2Principal(ctx, t)
					if err != nil {
						return err
					}
					if sharee == "" {
						return sharingUnsupported("second user has no calendar user address or principal")
					}
					cal := mkCal(ctx, t, "cal-18-12", "VEVENT")
					ok, err := davShareResource(ctx, t, cal, sharee, "read")
					if err != nil || !ok {
						return err
					}
					status, access, found, err := davShareeState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if !found {
						t.Errorf("DAV:invite omitted new sharee %s", sharee)
						return nil
					}
					if access != "read" {
						t.Errorf("sharee access = %q, want read", access)
					}
					switch status {
					case "invite-noresponse":
						t.Notef("server uses the invitation profile; mount creation requires the accept flow in roadmap 19l.6")
						return nil
					case "invite-accepted":
						mount, err := davFindMount(ctx, t, cal)
						if err != nil {
							return err
						}
						if mount == "" {
							t.Errorf("accepted share has no mount identifying %s", cal)
						}
					default:
						t.Errorf("new share has unexpected invitation status %q", status)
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
						return sharingUnsupported("second user has no calendar user address or principal")
					}
					cal := mkCal(ctx, t, "cal-18-13", "VEVENT")
					ok, err := davShareResource(ctx, t, cal, sharee, "read-write")
					if err != nil || !ok {
						return err
					}
					status, access, found, err := davShareeState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if !found || access != "read-write" {
						t.Errorf("DAV:invite sharee found=%v access=%q, want read-write", found, access)
					}
					if status == "invite-noresponse" {
						t.Notef("server uses the invitation profile; write access begins after the accept flow in roadmap 19l.6")
						return nil
					}
					if status != "invite-accepted" {
						t.Errorf("new read-write share has unexpected invitation status %q", status)
						return nil
					}
					mount, err := davFindMount(ctx, t, cal)
					if err != nil {
						return err
					}
					if mount == "" {
						t.Errorf("accepted read-write share has no mount identifying %s", cal)
						return nil
					}
					evt := icalEvent("share-18-13@caldavtest.local", "20260601T100000Z", "20260601T110000Z", "via mount")
					resp, err := t.Client2.Do(ctx, client.Request{
						Method:  "PUT",
						Path:    mount + "/e.ics",
						Body:    evt,
						Headers: map[string]string{"Content-Type": "text/calendar; charset=utf-8"},
					})
					if err != nil {
						return err
					}
					strictExpectStatus(t, "read-write sharee PUT", resp, 200, 201, 204)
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
						return sharingUnsupported("second user has no calendar user address or principal")
					}
					cal := mkCal(ctx, t, "cal-18-14", "VEVENT")
					ok, err := davShareResource(ctx, t, cal, sharee, "read-write")
					if err != nil || !ok {
						return err
					}
					status, _, found, err := davShareeState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if !found {
						t.Errorf("DAV:invite omitted sharee before revocation")
					}
					mount := ""
					if status == "invite-accepted" {
						mount, err = davFindMount(ctx, t, cal)
						if err != nil {
							return err
						}
					}
					ok, err = davShareResource(ctx, t, cal, sharee, "no-access")
					if err != nil || !ok {
						return err
					}
					_, _, found, err = davShareeState(ctx, t, cal, sharee)
					if err != nil {
						return err
					}
					if found {
						t.Errorf("revoked sharee remains in DAV:invite")
					}
					if mount == "" {
						t.Notef("no instant mount was available for post-revocation access testing")
						return nil
					}
					g, err := t.Client2.Do(ctx, client.Request{Method: "GET", Path: mount})
					if err != nil {
						return err
					}
					strictExpectNeedPrivileges(t, "GET after no-access revocation", g)
					return nil
				},
			},
			{
				ID: "18.15-share-resource-malformed", Group: "sharing-dav", Kind: harness.Negative,
				Requires: []string{"resource-sharing", "calendar-access"}, RequiresFunc: func(f *discovery.Features) bool { return davShareRequired(f) && calRequired(f) },
				Run: func(ctx context.Context, t *harness.T) error {
					cal := mkCal(ctx, t, "cal-18-15", "VEVENT")
					for i, body := range [][]byte{
						[]byte("not xml"),
						[]byte(`<?xml version="1.0"?><D:share-resource xmlns:D="DAV:"><D:sharee>`),
					} {
						resp, err := t.Fixtures.Request(ctx, "POST", cal, body, map[string]string{"Content-Type": "application/davsharing+xml; charset=utf-8"})
						if err != nil {
							return err
						}
						strictNon2xx(t, fmt.Sprintf("malformed share-resource variant %d", i), resp)
						_, propResp, err := t.Fixtures.Propfind(ctx, cal, "0", false, "<D:invite/>")
						if err != nil {
							return err
						}
						if !strictExpectStatus(t, "share-state after malformed share-resource", propResp, 207) {
							continue
						}
						root, xmlErr := strictParseXML(propResp.Body)
						if xmlErr != nil {
							t.Errorf("share-state PROPFIND returned malformed XML: %v", xmlErr)
							continue
						}
						response := strictXMLResponse(root, cal)
						if response == nil {
							t.Errorf("share-state PROPFIND omitted %s", cal)
							continue
						}
						invite := strictXMLProperty(response, davNamespace, "invite", 200)
						if len(strictXMLChildren(invite, davNamespace, "sharee")) != 0 {
							t.Errorf("malformed share-resource variant %d created a DAV:invite sharee", i)
						}
					}
					return nil
				},
			},
		},
	})
}
