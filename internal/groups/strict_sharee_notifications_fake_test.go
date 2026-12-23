package groups

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

type strictShareeFakeInvite struct {
	uid    string
	status string
	access string
}

type strictShareeFakeNotification struct {
	body     string
	property string
}

type strictShareeFakeAccount struct {
	principal     string
	address       string
	home          string
	notifications string
}

type strictShareeFake struct {
	mu            sync.Mutex
	fault         string
	calendars     map[string]bool
	invites       map[string]map[string]*strictShareeFakeInvite
	notifications map[string]map[string]strictShareeFakeNotification
	mounts        map[string]map[string]string
	counter       int
	created       int
	sharePosts    int
	documentReads int
}

type strictShareeFakeSnapshot struct {
	calendars     int
	invites       int
	mounts        int
	notifications int
	created       int
	sharePosts    int
	documentReads int
}

var strictShareeFakeUsers = map[string]strictShareeFakeAccount{
	"alice":   {principal: "/principals/alice/", address: "mailto:alice@example.test", home: "/calendars/alice/", notifications: "/notifications/alice/"},
	"bob":     {principal: "/principals/bob/", address: "mailto:bob@example.test", home: "/calendars/bob/", notifications: "/notifications/bob/"},
	"charlie": {principal: "/principals/charlie/", address: "mailto:charlie@example.test", home: "/calendars/charlie/", notifications: "/notifications/charlie/"},
}

func strictShareeFakeExistingNotification() strictShareeFakeNotification {
	return strictShareeFakeNotification{
		body:     `<CS:notification xmlns:CS="` + csNS + `"><CS:dtstamp>2026-01-01T00:00:00Z</CS:dtstamp><CS:systemstatus><CS:description>Existing</CS:description></CS:systemstatus></CS:notification>`,
		property: `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus/></CS:notificationtype>`,
	}
}

func newStrictShareeFake(fault string) *strictShareeFake {
	fake := &strictShareeFake{
		fault: fault, calendars: map[string]bool{}, invites: map[string]map[string]*strictShareeFakeInvite{},
		notifications: map[string]map[string]strictShareeFakeNotification{}, mounts: map[string]map[string]string{},
	}
	for user, info := range strictShareeFakeUsers {
		fake.notifications[user] = map[string]strictShareeFakeNotification{info.notifications + "existing.xml": strictShareeFakeExistingNotification()}
		fake.mounts[user] = map[string]string{}
	}
	if fault == "preexisting-mount" {
		fake.mounts["bob"]["/calendars/bob/existing-shared"] = "/calendars/alice/preexisting"
	}
	return fake
}

func (f *strictShareeFake) snapshot() strictShareeFakeSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	snapshot := strictShareeFakeSnapshot{calendars: len(f.calendars), created: f.created, sharePosts: f.sharePosts, documentReads: f.documentReads}
	for _, invites := range f.invites {
		snapshot.invites += len(invites)
	}
	for _, notifications := range f.notifications {
		snapshot.notifications += len(notifications)
	}
	for _, mounts := range f.mounts {
		snapshot.mounts += len(mounts)
	}
	return snapshot
}

func strictShareeFakeUser(r *http.Request) string {
	user, _, _ := r.BasicAuth()
	if _, ok := strictShareeFakeUsers[user]; ok {
		return user
	}
	return "alice"
}

func strictShareeFakeMultistatus(w http.ResponseWriter, href, property string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(href), property)
}

func (f *strictShareeFake) servePrincipal(w http.ResponseWriter, r *http.Request, user string, body []byte) {
	info := strictShareeFakeUsers[user]
	if r.URL.Path == "/" {
		strictShareeFakeMultistatus(w, "/", `<D:current-user-principal><D:href>`+info.principal+`</D:href></D:current-user-principal>`)
		return
	}
	property := ""
	switch {
	case strings.Contains(string(body), "notification-URL"):
		if f.fault == "third-user-missing" && user == "charlie" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop><CS:notification-URL xmlns:CS="%s"/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, info.principal, csNS)
			return
		}
		property = `<CS:notification-URL xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + info.notifications + `</D:href></CS:notification-URL>`
	case strings.Contains(string(body), "calendar-user-address-set"):
		property = `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + info.address + `</D:href></C:calendar-user-address-set>`
	case strings.Contains(string(body), "calendar-home-set"):
		property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + info.home + `</D:href></C:calendar-home-set>`
	}
	strictShareeFakeMultistatus(w, info.principal, property)
}

func (f *strictShareeFake) serveCalendarPropfind(w http.ResponseWriter, path string, body []byte) {
	property := ""
	if strings.Contains(string(body), "allowed-sharing-modes") {
		modes := `<CS:can-be-shared/>`
		if f.fault == "sharing-disabled" {
			modes = ""
		}
		property += `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `">` + modes + `</CS:allowed-sharing-modes>`
	}
	if strings.Contains(string(body), "invite") {
		property += `<CS:invite xmlns:CS="` + csNS + `" xmlns:D="DAV:">`
		addresses := make([]string, 0)
		for address := range f.invites[path] {
			addresses = append(addresses, address)
		}
		sort.Strings(addresses)
		for _, address := range addresses {
			invite := f.invites[path][address]
			property += `<CS:user><D:href>` + xmlEsc(address) + `</D:href><CS:` + invite.status + `/><CS:access><CS:` + invite.access + `/></CS:access></CS:user>`
		}
		property += `</CS:invite>`
	}
	strictShareeFakeMultistatus(w, path, property)
}

func (f *strictShareeFake) serveNotificationCollection(w http.ResponseWriter, user string) {
	hrefs := make([]string, 0)
	for href := range f.notifications[user] {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for _, href := range hrefs {
		notification := f.notifications[user][href]
		_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(href), notification.property)
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictShareeFake) serveHome(w http.ResponseWriter, user string) {
	hrefs := make([]string, 0)
	for href := range f.mounts[user] {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for _, href := range hrefs {
		owner := f.mounts[user][href]
		property := `<D:resourcetype xmlns:CS="` + csNS + `" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:collection/><C:calendar/><CS:shared/></D:resourcetype><CS:shared-url xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + xmlEsc(owner) + `</D:href></CS:shared-url>`
		_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(href), property)
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictShareeFake) addNotification(user, calendar, address, uid, status, access string) {
	if f.fault == "missing-second" && user == "bob" || f.fault == "missing-third" && user == "charlie" || f.fault == "missing-multi-third" && user == "charlie" && f.sharePosts > 0 {
		return
	}
	notificationStatus := status
	if f.fault == "wrong-status" {
		if status == "invite-deleted" {
			notificationStatus = "invite-noresponse"
		} else {
			notificationStatus = "invite-deleted"
		}
	}
	notificationAccess := access
	if f.fault == "wrong-access" {
		if access == "read" {
			notificationAccess = "read-write"
		} else {
			notificationAccess = "read"
		}
	}
	href := ""
	if f.fault == "coalesce-updates" {
		href = strictShareeFakeUsers[user].notifications + uid + ".xml"
	} else {
		f.counter++
		href = fmt.Sprintf("%sn-%d.xml", strictShareeFakeUsers[user].notifications, f.counter)
	}
	body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp><CS:invite-notification><CS:uid>` + xmlEsc(uid) + `</CS:uid><D:href>` + xmlEsc(address) + `</D:href><CS:` + notificationStatus + `/><CS:access><CS:` + notificationAccess + `/></CS:access><CS:hosturl><D:href>` + xmlEsc(calendar) + `</D:href></CS:hosturl><CS:organizer><D:href>mailto:alice@example.test</D:href></CS:organizer></CS:invite-notification></CS:notification>`
	property := `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-notification/></CS:notificationtype>`
	f.notifications[user][href] = strictShareeFakeNotification{body: body, property: property}
	if f.fault == "duplicate-changed" {
		f.counter++
		duplicate := fmt.Sprintf("%sduplicate-%d.xml", strictShareeFakeUsers[user].notifications, f.counter)
		f.notifications[user][duplicate] = strictShareeFakeNotification{body: body, property: property}
	}
}

func (f *strictShareeFake) serveShare(w http.ResponseWriter, path string, body []byte) {
	if f.fault == "share-refused" || !f.calendars[path] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f.sharePosts++
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if f.invites[path] == nil {
		f.invites[path] = map[string]*strictShareeFakeInvite{}
	}
	for _, instruction := range root.Children {
		if instruction.Name.Space != calendarserverNS || instruction.Name.Local != "set" && instruction.Name.Local != "remove" {
			continue
		}
		address := strictXMLText(strictXMLFirst(instruction, davNamespace, "href"))
		user := ""
		for candidate, info := range strictShareeFakeUsers {
			if info.address == address {
				user = candidate
				break
			}
		}
		if user == "" || user == "alice" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		current := f.invites[path][address]
		if instruction.Name.Local == "set" {
			mode := "read"
			if strictXMLFirst(instruction, calendarserverNS, "read-write") != nil {
				mode = "read-write"
			}
			changed := current == nil || current.access != mode
			if current == nil {
				f.counter++
				status := "invite-noresponse"
				if f.fault == "instant-accepted" {
					status = "invite-accepted"
					mount := fmt.Sprintf("%smount-%d", strictShareeFakeUsers[user].home, f.counter)
					f.mounts[user][mount] = path
				}
				current = &strictShareeFakeInvite{uid: fmt.Sprintf("invite-%d", f.counter), status: status}
				f.invites[path][address] = current
			}
			current.access = mode
			if changed || f.fault == "duplicate-unchanged" {
				f.addNotification(user, path, address, current.uid, current.status, mode)
			}
			continue
		}
		if current != nil {
			f.addNotification(user, path, address, current.uid, "invite-deleted", current.access)
			delete(f.invites[path], address)
			for mount, owner := range f.mounts[user] {
				if owner == path {
					delete(f.mounts[user], mount)
				}
			}
		} else if f.fault == "duplicate-unchanged" {
			f.counter++
			f.addNotification(user, path, address, fmt.Sprintf("removed-%d", f.counter), "invite-deleted", "read")
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictShareeFake) deleteCalendar(path string) {
	for address, invite := range f.invites[path] {
		user := ""
		for candidate, info := range strictShareeFakeUsers {
			if info.address == address {
				user = candidate
				break
			}
		}
		if user != "" {
			f.addNotification(user, path, address, invite.uid, "invite-deleted", invite.access)
		}
	}
	delete(f.calendars, path)
	delete(f.invites, path)
}

func (f *strictShareeFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user := strictShareeFakeUser(r)
	info := strictShareeFakeUsers[user]
	path := r.URL.Path
	body, _ := io.ReadAll(r.Body)
	if r.Method == "PROPFIND" && (path == "/" || path == info.principal || strings.TrimSuffix(path, "/") == strings.TrimSuffix(info.principal, "/")) {
		f.servePrincipal(w, r, user, body)
		return
	}
	if r.Method == "PROPFIND" && (path == info.notifications || path == strings.TrimSuffix(info.notifications, "/")) {
		f.serveNotificationCollection(w, user)
		return
	}
	if r.Method == "PROPFIND" && (path == info.home || path == strings.TrimSuffix(info.home, "/")) {
		f.serveHome(w, user)
		return
	}
	if r.Method == "PROPFIND" && f.calendars[path] {
		f.serveCalendarPropfind(w, path, body)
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
	if r.Method == "POST" && f.calendars[path] {
		f.serveShare(w, path, body)
		return
	}
	if r.Method == "GET" {
		if notification, ok := f.notifications[user][path]; ok {
			f.documentReads++
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(notification.body))
			return
		}
		if f.calendars[path] {
			w.WriteHeader(http.StatusOK)
			return
		}
		if _, ok := f.mounts[user][path]; ok {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == "DELETE" {
		if f.fault == "cleanup-residual" && strings.HasPrefix(path, info.notifications) && !strings.HasSuffix(path, "/existing.xml") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if f.calendars[path] {
			f.deleteCalendar(path)
		}
		delete(f.notifications[user], path)
		delete(f.mounts[user], path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}
