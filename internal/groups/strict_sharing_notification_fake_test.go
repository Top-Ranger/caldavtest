package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

type strictSharingFakeInvite struct {
	uid      string
	calendar string
	sharee   string
	status   string
	access   string
}

type strictSharingFakeNotification struct {
	body     string
	property string
}

type strictSharingNotificationFake struct {
	mu             sync.Mutex
	fault          string
	calendars      map[string]bool
	collections    map[string]bool
	sharedOwners   map[string]bool
	mounts         map[string]bool
	mountOwners    map[string]string
	invites        map[string]*strictSharingFakeInvite
	notifications  map[string]strictSharingFakeNotification
	counter        int
	created        int
	sharePosts     int
	replyPosts     int
	documentReads  int
	putRequests    int
	mkcolRequests  int
	patchRequests  int
	unrelatedAdded bool
}

type strictSharingNotificationSnapshot struct {
	calendars     int
	collections   int
	sharedOwners  int
	mounts        int
	mountOwners   int
	invites       int
	notifications int
	created       int
	sharePosts    int
	replyPosts    int
	documentReads int
	putRequests   int
	mkcolRequests int
	patchRequests int
}

func strictSharingFakeProperty(user, body string) string {
	if strings.Contains(body, "notification-URL") {
		return `<CS:notification-URL xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>/notifications/` + user + `/</D:href></CS:notification-URL>`
	}
	if strings.Contains(body, "current-user-principal") {
		return `<D:current-user-principal><D:href>/principals/` + user + `/</D:href></D:current-user-principal>`
	}
	if strings.Contains(body, "calendar-user-address-set") {
		return `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>mailto:` + user + `@example.test</D:href></C:calendar-user-address-set>`
	}
	if strings.Contains(body, "calendar-home-set") {
		return `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>/calendars/` + user + `/</D:href></C:calendar-home-set>`
	}
	return ""
}

func strictSharingFakeMultistatus(w http.ResponseWriter, href, property string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(href), property)
}

func strictSharingFakeExistingNotification(user string) strictSharingFakeNotification {
	return strictSharingFakeNotification{
		body:     `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>2026-01-01T00:00:00Z</CS:dtstamp><CS:systemstatus type="low"><CS:description>Existing</CS:description></CS:systemstatus></CS:notification>`,
		property: `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus type="low"/></CS:notificationtype>`,
	}
}

func newStrictSharingNotificationFake(fault string) *strictSharingNotificationFake {
	fake := &strictSharingNotificationFake{
		fault: fault, calendars: map[string]bool{}, collections: map[string]bool{}, sharedOwners: map[string]bool{}, mounts: map[string]bool{}, mountOwners: map[string]string{}, invites: map[string]*strictSharingFakeInvite{},
		notifications: map[string]strictSharingFakeNotification{
			"/notifications/alice/existing.xml": strictSharingFakeExistingNotification("alice"),
			"/notifications/bob/existing.xml":   strictSharingFakeExistingNotification("bob"),
		},
	}
	if fault == "preexisting-mount" {
		fake.mounts["/calendars/bob/existing-shared"] = true
		fake.mountOwners["/calendars/bob/existing-shared"] = "/calendars/alice/preexisting"
	}
	return fake
}

func (f *strictSharingNotificationFake) snapshot() strictSharingNotificationSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strictSharingNotificationSnapshot{
		calendars: len(f.calendars), collections: len(f.collections), sharedOwners: len(f.sharedOwners), mounts: len(f.mounts), mountOwners: len(f.mountOwners), invites: len(f.invites), notifications: len(f.notifications),
		created: f.created, sharePosts: f.sharePosts, replyPosts: f.replyPosts, documentReads: f.documentReads,
		putRequests: f.putRequests, mkcolRequests: f.mkcolRequests, patchRequests: f.patchRequests,
	}
}

func (f *strictSharingNotificationFake) addNotification(user, kind, status, uid, calendar, inReplyTo string) {
	href := ""
	if (f.fault == "coalesce-updates" || f.fault == "instant-accepted-coalesce") && user == "bob" && kind == "invite-notification" {
		for candidate, notification := range f.notifications {
			if strings.HasPrefix(candidate, "/notifications/bob/") && strings.Contains(notification.body, "<CS:invite-notification") && strings.Contains(notification.body, xmlEsc(calendar)) {
				href = candidate
				break
			}
		}
	}
	if href == "" {
		f.counter++
		href = fmt.Sprintf("/notifications/%s/n-%d.xml", user, f.counter)
	}
	attribute := ""
	propertyAttribute := ""
	if f.fault == "attribute-mismatch" {
		attribute = ` data-test="body"`
		propertyAttribute = ` data-test="property"`
	}
	var child string
	if kind == "invite-notification" {
		access := "read-write"
		for _, invite := range f.invites {
			if invite.calendar == calendar {
				access = invite.access
				break
			}
		}
		child = `<CS:invite-notification` + attribute + `><CS:uid>` + xmlEsc(uid) + `</CS:uid><D:href>mailto:bob@example.test</D:href><CS:` + status + `/><CS:access><CS:` + access + `/></CS:access><CS:hosturl><D:href>` + xmlEsc(calendar) + `</D:href></CS:hosturl><CS:organizer><D:href>mailto:alice@example.test</D:href></CS:organizer></CS:invite-notification>`
	} else {
		child = `<CS:invite-reply` + attribute + `><D:href>mailto:bob@example.test</D:href><CS:` + status + `/><CS:hosturl><D:href>` + xmlEsc(calendar) + `</D:href></CS:hosturl><CS:in-reply-to>` + xmlEsc(inReplyTo) + `</CS:in-reply-to></CS:invite-reply>`
	}
	stamp := `<CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp>`
	if f.fault == "missing-dtstamp" {
		stamp = ""
	}
	body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:">` + stamp + child + `</CS:notification>`
	propertyName := kind
	if f.fault == "type-mismatch" {
		propertyName = "invite-reply"
		if kind == "invite-reply" {
			propertyName = "invite-notification"
		}
	}
	propertyChild := `<CS:` + propertyName + propertyAttribute + `/>`
	if f.fault == "property-content" {
		propertyChild = `<CS:` + propertyName + propertyAttribute + `>copied</CS:` + propertyName + `>`
	}
	property := `<CS:notificationtype xmlns:CS="` + csNS + `">` + propertyChild + `</CS:notificationtype>`
	f.notifications[href] = strictSharingFakeNotification{body: body, property: property}
}

func strictSharingFakeUser(r *http.Request) string {
	user, _, _ := r.BasicAuth()
	if user == "bob" {
		return "bob"
	}
	return "alice"
}

func (f *strictSharingNotificationFake) servePrincipal(w http.ResponseWriter, r *http.Request, user string, body []byte) {
	if f.fault == "notification-url-missing" && strings.Contains(string(body), "notification-URL") {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/principals/%s/</D:href><D:propstat><D:prop><CS:notification-URL xmlns:CS="%s"/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, user, csNS)
		return
	}
	strictSharingFakeMultistatus(w, "/principals/"+user+"/", strictSharingFakeProperty(user, string(body)))
}

func (f *strictSharingNotificationFake) serveNotifications(w http.ResponseWriter, user string) {
	prefix := "/notifications/" + user + "/"
	hrefs := make([]string, 0)
	for href := range f.notifications {
		if strings.HasPrefix(href, prefix) {
			hrefs = append(hrefs, href)
		}
	}
	for href := range f.collections {
		if strings.HasPrefix(href, prefix) {
			hrefs = append(hrefs, href)
		}
	}
	sort.Strings(hrefs)
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for _, href := range hrefs {
		if notification, ok := f.notifications[href]; ok {
			_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(href), notification.property)
		} else {
			_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop><CS:notificationtype xmlns:CS="%s"/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response>`, xmlEsc(href), csNS)
		}
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictSharingNotificationFake) serveShare(w http.ResponseWriter, path string, body []byte) {
	if f.fault == "share-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if !f.calendars[path] {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	f.sharePosts++
	if f.fault == "unrelated-notification" && !f.unrelatedAdded {
		f.notifications["/notifications/bob/unrelated.xml"] = strictSharingFakeExistingNotification("bob")
		f.unrelatedAdded = true
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	set := strictXMLFirst(root, calendarserverNS, "set")
	remove := strictXMLFirst(root, calendarserverNS, "remove")
	invite := f.invites[path]
	if set != nil {
		f.sharedOwners[path] = true
		sharee := strictXMLText(strictXMLFirst(set, davNamespace, "href"))
		access := "read"
		if strictXMLFirst(set, calendarserverNS, "read-write") != nil {
			access = "read-write"
		}
		status := "invite-noresponse"
		if invite == nil {
			if f.fault == "instant-accepted" || f.fault == "instant-accepted-coalesce" || f.fault == "instant-accepted-property" {
				status = "invite-accepted"
			}
			f.counter++
			invite = &strictSharingFakeInvite{uid: fmt.Sprintf("invite-%d", f.counter), calendar: path, sharee: sharee, status: status, access: access}
			f.invites[path] = invite
		} else {
			invite.access = access
			status = invite.status
		}
		if f.fault == "invalid-status" && invite.status != "invite-noresponse" {
			status = "invite-invalid"
		}
		if !((f.fault == "ignore-accepted-update" && status == "invite-accepted") || (f.fault == "ignore-declined-update" && status == "invite-declined") || f.fault == "missing-notification") {
			f.addNotification("bob", "invite-notification", status, invite.uid, path, "")
		}
		if f.fault == "instant-accepted-property" && len(f.mountOwners) == 0 {
			f.counter++
			mount := fmt.Sprintf("/calendars/bob/mount-%d", f.counter)
			f.mounts[mount] = true
			f.mountOwners[mount] = path
		}
	} else if remove != nil && invite != nil {
		if f.fault != "owner-marker-stale" {
			delete(f.sharedOwners, path)
		}
		if f.fault != "missing-notification" {
			f.addNotification("bob", "invite-notification", "invite-deleted", invite.uid, path, "")
		}
		delete(f.invites, path)
	} else {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictSharingNotificationFake) serveReply(w http.ResponseWriter, body []byte) {
	f.replyPosts++
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	uid := strictXMLText(strictXMLFirst(root, calendarserverNS, "in-reply-to"))
	var invite *strictSharingFakeInvite
	for _, candidate := range f.invites {
		if candidate.uid == uid {
			invite = candidate
			break
		}
	}
	if invite == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	status := "invite-accepted"
	action := "accept"
	if strictXMLFirst(root, calendarserverNS, "invite-declined") != nil {
		status = "invite-declined"
		action = "decline"
	}
	invite.status = status
	if f.fault != "ignore-owner-reply" {
		f.addNotification("alice", "invite-reply", status, uid, invite.calendar, uid)
	}
	if action == "decline" {
		w.WriteHeader(http.StatusOK)
		return
	}
	f.counter++
	mount := fmt.Sprintf("/calendars/bob/mount-%d", f.counter)
	f.mounts[mount] = true
	f.mountOwners[mount] = invite.calendar
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<CS:shared-as xmlns:CS="%s" xmlns:D="DAV:"><D:href>%s</D:href></CS:shared-as>`, csNS, mount)
}

func strictSharingFakePatch(w http.ResponseWriter, path, property string, code int) {
	status := "HTTP/1.1 403 Forbidden"
	if code == 200 {
		status = "HTTP/1.1 200 OK"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>%s</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path), property, status)
}

func (f *strictSharingNotificationFake) serveResourcePropfind(w http.ResponseWriter, path string, body []byte) {
	if f.collections[path] {
		if strings.Contains(string(body), "notificationtype") {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop><CS:notificationtype xmlns:CS="%s"/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path), csNS)
			return
		}
		strictSharingFakeMultistatus(w, path, `<D:resourcetype><D:collection/></D:resourcetype>`)
		return
	}
	notification := f.notifications[path]
	property := `<D:resourcetype/>`
	if strings.Contains(string(body), "allprop") {
		property = `<D:displayname>notification</D:displayname>`
		if f.fault == "allprop-includes" {
			property += notification.property
		}
	} else if strings.Contains(string(body), "notificationtype") {
		property = notification.property
	}
	strictSharingFakeMultistatus(w, path, property)
}

func (f *strictSharingNotificationFake) servePutNotification(w http.ResponseWriter, path string, body []byte) {
	f.putRequests++
	if f.fault == "put-accept" || f.fault == "put-mutation" {
		f.notifications[path] = strictSharingFakeNotification{body: string(body), property: `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus type="low"/></CS:notificationtype>`}
	}
	if f.fault == "put-accept" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusForbidden)
}

func (f *strictSharingNotificationFake) serveMkcolNotification(w http.ResponseWriter, path string) {
	f.mkcolRequests++
	if f.fault == "mkcol-accept" || f.fault == "mkcol-mutation" {
		f.collections[path] = true
	}
	if f.fault == "mkcol-accept" {
		w.WriteHeader(http.StatusCreated)
		return
	}
	w.WriteHeader(http.StatusForbidden)
}

func (f *strictSharingNotificationFake) servePatchNotification(w http.ResponseWriter, path string) {
	f.patchRequests++
	notification, ok := f.notifications[path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if f.fault == "proppatch-ok" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if f.fault == "proppatch-high-level" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:cannot-modify-protected-property/></D:error>`))
		return
	}
	property := `<CS:notificationtype xmlns:CS="` + csNS + `"/>`
	code := 403
	if f.fault == "proppatch-accept" {
		code = 200
	}
	if f.fault == "proppatch-accept" || f.fault == "proppatch-mutation" {
		notification.property = `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-reply/></CS:notificationtype>`
		f.notifications[path] = notification
		property = notification.property
	}
	strictSharingFakePatch(w, path, property, code)
}

func (f *strictSharingNotificationFake) ownerCalendarProperty(path, body string) string {
	property := ""
	if strings.Contains(body, "resourcetype") {
		marker := ""
		if f.sharedOwners[path] && f.fault != "owner-marker-missing" {
			marker += `<CS:shared-owner/>`
		}
		if f.sharedOwners[path] && f.fault == "owner-shared-marker" {
			marker += `<CS:shared/>`
		}
		property += `<D:resourcetype xmlns:CS="` + csNS + `"><D:collection/><C:calendar xmlns:C="urn:ietf:params:xml:ns:caldav"/>` + marker + `</D:resourcetype>`
	}
	if strings.Contains(body, "allowed-sharing-modes") {
		modes := `<CS:can-be-shared/>`
		if f.fault == "sharing-disabled" {
			modes = ""
		}
		if f.fault == "publish-allowed" {
			modes += `<CS:can-be-published/>`
		}
		if f.fault == "modes-duplicate" {
			modes += `<CS:can-be-shared/>`
		}
		if f.fault == "modes-unknown" {
			modes += `<CS:unknown-mode/>`
		}
		property += `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `">` + modes + `</CS:allowed-sharing-modes>`
	}
	if strings.Contains(body, "invite") {
		if invite := f.invites[path]; invite != nil {
			property += `<CS:invite xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:user><D:href>` + xmlEsc(invite.sharee) + `</D:href><CS:` + invite.status + `/><CS:access><CS:` + invite.access + `/></CS:access></CS:user></CS:invite>`
		} else {
			property += `<CS:invite xmlns:CS="` + csNS + `" xmlns:D="DAV:"/>`
		}
	}
	return property
}

func (f *strictSharingNotificationFake) mountProperty(path string) string {
	ownerCalendar := f.mountOwners[path]
	marker := `<CS:shared/>`
	if f.fault == "sharee-marker-missing" {
		marker = ""
	}
	if f.fault == "sharee-owner-marker" {
		marker += `<CS:shared-owner/>`
	}
	property := `<D:resourcetype xmlns:CS="` + csNS + `"><D:collection/><C:calendar xmlns:C="urn:ietf:params:xml:ns:caldav"/>` + marker + `</D:resourcetype>`
	if f.fault != "shared-url-missing" {
		target := ownerCalendar
		if f.fault == "shared-url-wrong" {
			target = "/calendars/alice/wrong"
		}
		property += `<CS:shared-url xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + xmlEsc(target) + `</D:href></CS:shared-url>`
	}
	if f.fault != "owner-missing" {
		owner := "/principals/alice/"
		if f.fault == "owner-wrong" {
			owner = "/principals/bob/"
		}
		property += `<D:owner><D:href>` + owner + `</D:href></D:owner>`
	}
	if f.fault != "mount-invite-missing" {
		invite := `<CS:invite xmlns:CS="` + csNS + `" xmlns:D="DAV:">`
		if f.fault != "organizer-missing" {
			organizer := "mailto:alice@example.test"
			if f.fault == "organizer-wrong" {
				organizer = "mailto:bob@example.test"
			}
			invite += `<CS:organizer><D:href>` + organizer + `</D:href></CS:organizer>`
		}
		if f.fault != "privacy-no-users" {
			status := "invite-accepted"
			access := "read-write"
			if current := f.invites[ownerCalendar]; current != nil {
				status = current.status
				access = current.access
			}
			invite += `<CS:user><D:href>mailto:bob@example.test</D:href><CS:` + status + `/><CS:access><CS:` + access + `/></CS:access></CS:user>`
		}
		property += invite + `</CS:invite>`
	}
	if f.fault != "mount-modes-absent" {
		property += `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-shared/></CS:allowed-sharing-modes>`
	}
	return property
}

func (f *strictSharingNotificationFake) serveHome(w http.ResponseWriter) {
	hrefs := make([]string, 0)
	for href := range f.mounts {
		if strings.HasPrefix(href, "/calendars/bob/") {
			hrefs = append(hrefs, href)
		}
	}
	sort.Strings(hrefs)
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for _, href := range hrefs {
		_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(href), f.mountProperty(href))
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictSharingNotificationFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user := strictSharingFakeUser(r)
	path := r.URL.Path
	body, _ := io.ReadAll(r.Body)
	if r.Method == "PROPFIND" && (path == "/" || path == "/principals/"+user || path == "/principals/"+user+"/") {
		f.servePrincipal(w, r, user, body)
		return
	}
	if r.Method == "PROPFIND" && strings.HasPrefix(path, "/notifications/") {
		if path == "/notifications/"+user+"/" || path == "/notifications/"+user {
			f.serveNotifications(w, user)
			return
		}
		if _, ok := f.notifications[path]; ok {
			f.serveResourcePropfind(w, path, body)
			return
		}
		if f.collections[path] {
			f.serveResourcePropfind(w, path, body)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == "PUT" && strings.HasPrefix(path, "/notifications/") {
		f.servePutNotification(w, path, body)
		return
	}
	if r.Method == "MKCOL" && strings.HasPrefix(path, "/notifications/") {
		f.serveMkcolNotification(w, path)
		return
	}
	if r.Method == "PROPPATCH" && strings.HasPrefix(path, "/notifications/") {
		f.servePatchNotification(w, path)
		return
	}
	if r.Method == "MKCALENDAR" {
		if f.fault == "fixture-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendars[path] = true
		f.created++
		w.WriteHeader(http.StatusCreated)
		return
	}
	if r.Method == "PROPFIND" && user == "bob" && (path == "/calendars/bob" || path == "/calendars/bob/") {
		f.serveHome(w)
		return
	}
	if r.Method == "PROPFIND" && f.calendars[path] {
		strictSharingFakeMultistatus(w, path, f.ownerCalendarProperty(path, string(body)))
		return
	}
	if r.Method == "POST" && strings.HasPrefix(path, "/calendars/alice/") {
		f.serveShare(w, path, body)
		return
	}
	if r.Method == "POST" && (path == "/calendars/bob" || path == "/calendars/bob/") {
		f.serveReply(w, body)
		return
	}
	if r.Method == "GET" {
		if notification, ok := f.notifications[path]; ok {
			f.documentReads++
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(notification.body))
			return
		}
		if f.calendars[path] || f.collections[path] || f.mounts[path] {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == "DELETE" {
		if f.fault == "cleanup-residual" && strings.HasPrefix(path, "/notifications/") && !strings.HasSuffix(path, "/existing.xml") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(path, "/calendars/alice/") && f.calendars[path] {
			if invite := f.invites[path]; invite != nil && f.fault != "missing-notification" {
				f.addNotification("bob", "invite-notification", "invite-deleted", invite.uid, path, "")
			}
			delete(f.invites, path)
		}
		delete(f.calendars, path)
		delete(f.collections, path)
		delete(f.sharedOwners, path)
		delete(f.mounts, path)
		delete(f.mountOwners, path)
		delete(f.notifications, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}
