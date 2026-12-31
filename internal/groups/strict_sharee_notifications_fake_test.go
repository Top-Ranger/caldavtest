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
	objects       map[string][]byte
	everShared    map[string]bool
	removeSeen    map[string]bool
	counter       int
	created       int
	sharePosts    int
	replyPosts    int
	documentReads int
}

type strictShareeFakeSnapshot struct {
	calendars     int
	invites       int
	mounts        int
	notifications int
	objects       int
	created       int
	sharePosts    int
	replyPosts    int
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
		objects: map[string][]byte{}, everShared: map[string]bool{}, removeSeen: map[string]bool{},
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
	snapshot := strictShareeFakeSnapshot{calendars: len(f.calendars), objects: len(f.objects), created: f.created, sharePosts: f.sharePosts, replyPosts: f.replyPosts, documentReads: f.documentReads}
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
	if strings.Contains(string(body), "resourcetype") {
		shared := len(f.invites[path]) != 0 || f.fault == "owner-marker-stale" && f.everShared[path]
		if f.fault == "owner-marker-partial" && f.removeSeen[path] {
			shared = false
		}
		marker := ""
		if shared && f.fault != "owner-marker-missing" {
			marker = `<CS:shared-owner/>`
		}
		property += `<D:resourcetype xmlns:CS="` + csNS + `" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:collection/><C:calendar/>` + marker + `</D:resourcetype>`
	}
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
	if status == "invite-deleted" && (f.fault == "missing-delete-second" && user == "bob" || f.fault == "missing-delete-third" && user == "charlie") {
		return
	}
	notificationStatus := status
	if f.fault == "wrong-status" || f.fault == "wrong-delete-status" && status == "invite-deleted" {
		if status == "invite-deleted" {
			notificationStatus = "invite-noresponse"
		} else {
			notificationStatus = "invite-deleted"
		}
	}
	notificationUID := uid
	if f.fault == "wrong-delete-uid" && status == "invite-deleted" {
		notificationUID = "wrong-" + uid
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
	body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp><CS:invite-notification><CS:uid>` + xmlEsc(notificationUID) + `</CS:uid><D:href>` + xmlEsc(address) + `</D:href><CS:` + notificationStatus + `/><CS:access><CS:` + notificationAccess + `/></CS:access><CS:hosturl><D:href>` + xmlEsc(calendar) + `</D:href></CS:hosturl><CS:organizer><D:href>mailto:alice@example.test</D:href></CS:organizer></CS:invite-notification></CS:notification>`
	property := `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-notification/></CS:notificationtype>`
	f.notifications[user][href] = strictShareeFakeNotification{body: body, property: property}
	if f.fault == "duplicate-changed" {
		f.counter++
		duplicate := fmt.Sprintf("%sduplicate-%d.xml", strictShareeFakeUsers[user].notifications, f.counter)
		f.notifications[user][duplicate] = strictShareeFakeNotification{body: body, property: property}
	}
}

func strictShareeFakeInstructionValid(instruction *strictXMLNode) bool {
	hrefs := strictXMLChildren(instruction, davNamespace, "href")
	if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
		return false
	}
	if instruction.Name.Local == "remove" {
		return len(instruction.Children) == 1
	}
	access := 0
	for _, child := range instruction.Children {
		if child.Name.Space == davNamespace && child.Name.Local == "href" || child.Name.Space == calendarserverNS && (child.Name.Local == "common-name" || child.Name.Local == "summary") {
			continue
		}
		if child.Name.Space == calendarserverNS && (child.Name.Local == "read" || child.Name.Local == "read-write") {
			access++
			continue
		}
		return false
	}
	return access == 1
}

func strictShareeFakeShareValid(root *strictXMLNode) bool {
	if root.Name.Space != calendarserverNS || root.Name.Local != "share" || len(root.Children) == 0 {
		return false
	}
	for _, instruction := range root.Children {
		if instruction.Name.Space != calendarserverNS || instruction.Name.Local != "set" && instruction.Name.Local != "remove" || !strictShareeFakeInstructionValid(instruction) {
			return false
		}
	}
	return true
}

func strictShareeFakePartialShare(root *strictXMLNode) bool {
	if root.Name.Space != calendarserverNS || root.Name.Local != "share" || len(root.Children) != 2 {
		return false
	}
	first := strictShareeFakeInstructionValid(root.Children[0])
	second := strictShareeFakeInstructionValid(root.Children[1])
	return first != second
}

func (f *strictShareeFake) serveShare(w http.ResponseWriter, path string, body []byte) {
	if f.fault == "share-refused" || !f.calendars[path] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f.sharePosts++
	root, err := strictParseXML(body)
	if err != nil {
		if f.fault == "invalid-status-200" {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	valid := strictShareeFakeShareValid(root)
	partial := f.fault == "mixed-partial" && strictShareeFakePartialShare(root)
	if !valid && f.fault == "invalid-status-200" || !valid && f.fault == "empty-share-accepted" && len(root.Children) == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}
	if !valid && f.fault != "share-invalid-mutation" && !partial {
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
		if partial && !strictShareeFakeInstructionValid(instruction) {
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
			f.everShared[path] = true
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
			f.removeSeen[path] = true
			f.addNotification(user, path, address, current.uid, "invite-deleted", current.access)
			if f.fault != "invite-retained" {
				delete(f.invites[path], address)
			}
			if f.fault == "owner-data-lost" {
				for object := range f.objects {
					if strings.HasPrefix(object, strings.TrimSuffix(path, "/")+"/") {
						delete(f.objects, object)
					}
				}
			}
			if f.fault != "access-retained" {
				for mount, owner := range f.mounts[user] {
					if owner == path {
						delete(f.mounts[user], mount)
					}
				}
			}
			if f.fault == "access-revoked-early" {
				for candidate := range f.mounts {
					for mount, owner := range f.mounts[candidate] {
						if owner == path {
							delete(f.mounts[candidate], mount)
						}
					}
				}
			}
		} else if f.fault == "duplicate-unchanged" {
			f.counter++
			f.addNotification(user, path, address, fmt.Sprintf("removed-%d", f.counter), "invite-deleted", "read")
		}
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictShareeFake) replyValid(root *strictXMLNode, user string) (string, string, string, bool) {
	info := strictShareeFakeUsers[user]
	if root.Name.Space != calendarserverNS || root.Name.Local != "invite-reply" {
		return "", "", "", false
	}
	hrefs := strictXMLChildren(root, davNamespace, "href")
	if len(hrefs) != 1 || strictXMLText(hrefs[0]) != info.address {
		return "", "", "", false
	}
	action := ""
	for _, child := range root.Children {
		switch {
		case child.Name.Space == davNamespace && child.Name.Local == "href":
		case child.Name.Space == calendarserverNS && (child.Name.Local == "hosturl" || child.Name.Local == "in-reply-to" || child.Name.Local == "summary"):
		case child.Name.Space == calendarserverNS && (child.Name.Local == "invite-accepted" || child.Name.Local == "invite-declined"):
			if action != "" {
				return "", "", "", false
			}
			action = child.Name.Local
		default:
			return "", "", "", false
		}
	}
	if action == "" {
		return "", "", "", false
	}
	hosts := strictXMLChildren(root, calendarserverNS, "hosturl")
	replies := strictXMLChildren(root, calendarserverNS, "in-reply-to")
	if len(hosts) != 1 || len(replies) != 1 {
		return "", "", "", false
	}
	hostHrefs := strictXMLChildren(hosts[0], davNamespace, "href")
	uid := strings.TrimSpace(strictXMLText(replies[0]))
	if len(hostHrefs) != 1 || uid == "" {
		return "", "", "", false
	}
	calendar := strictXMLText(hostHrefs[0])
	invite := f.invites[calendar][info.address]
	if invite == nil || invite.uid != uid {
		return "", "", "", false
	}
	return calendar, uid, action, true
}

func (f *strictShareeFake) addReplyNotification(user, calendar, uid, action string) {
	f.counter++
	href := fmt.Sprintf("%sreply-%d.xml", strictShareeFakeUsers["alice"].notifications, f.counter)
	status := "invite-accepted"
	if action == "invite-declined" {
		status = "invite-declined"
	}
	body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>2026-02-03T04:05:06Z</CS:dtstamp><CS:invite-reply><D:href>` + xmlEsc(strictShareeFakeUsers[user].address) + `</D:href><CS:` + status + `/><CS:hosturl><D:href>` + xmlEsc(calendar) + `</D:href></CS:hosturl><CS:in-reply-to>` + xmlEsc(uid) + `</CS:in-reply-to></CS:invite-reply></CS:notification>`
	property := `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-reply/></CS:notificationtype>`
	f.notifications["alice"][href] = strictShareeFakeNotification{body: body, property: property}
}

func (f *strictShareeFake) serveReply(w http.ResponseWriter, r *http.Request, user string, body []byte) {
	f.replyPosts++
	root, err := strictParseXML(body)
	if err != nil {
		if f.fault == "invalid-status-200" {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusBadRequest)
		}
		return
	}
	calendar, uid, action, valid := f.replyValid(root, user)
	if !valid && f.fault == "invalid-status-200" {
		w.WriteHeader(http.StatusOK)
		return
	}
	if !valid && f.fault == "reply-invalid-mutation" {
		calendar = strictXMLText(strictXMLFirst(strictXMLFirst(root, calendarserverNS, "hosturl"), davNamespace, "href"))
		uid = strictXMLText(strictXMLFirst(root, calendarserverNS, "in-reply-to"))
		action = "invite-accepted"
		f.counter++
		mount := fmt.Sprintf("%smount-%d", strictShareeFakeUsers[user].home, f.counter)
		f.mounts[user][mount] = calendar
		f.addReplyNotification(user, calendar, uid, action)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprintf(w, `<CS:shared-as xmlns:CS="%s" xmlns:D="DAV:"><D:href>%s</D:href></CS:shared-as>`, csNS, mount)
		return
	}
	if !valid {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	info := strictShareeFakeUsers[user]
	f.invites[calendar][info.address].status = action
	f.addReplyNotification(user, calendar, uid, action)
	if action == "invite-declined" {
		w.WriteHeader(http.StatusOK)
		return
	}
	f.counter++
	mount := fmt.Sprintf("%smount-%d", info.home, f.counter)
	f.mounts[user][mount] = calendar
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(w, `<CS:shared-as xmlns:CS="%s" xmlns:D="DAV:"><D:href>%s</D:href></CS:shared-as>`, csNS, mount)
}

func (f *strictShareeFake) serveObjectGet(w http.ResponseWriter, user, path string) bool {
	if body, ok := f.objects[path]; ok && user == "alice" {
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return true
	}
	for mount, owner := range f.mounts[user] {
		prefix := strings.TrimSuffix(mount, "/") + "/"
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		body, ok := f.objects[strings.TrimSuffix(owner, "/")+"/"+strings.TrimPrefix(path, prefix)]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return true
	}
	for calendar := range f.calendars {
		prefix := strings.TrimSuffix(calendar, "/") + "/"
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		body, ok := f.objects[path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		invite := f.invites[calendar][strictShareeFakeUsers[user].address]
		if user != "alice" && (invite == nil || invite.status != "invite-accepted") {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return true
	}
	return false
}

func (f *strictShareeFake) serveObjectPut(w http.ResponseWriter, user, path string, body []byte) bool {
	for mount, owner := range f.mounts[user] {
		prefix := strings.TrimSuffix(mount, "/") + "/"
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		invite := f.invites[owner][strictShareeFakeUsers[user].address]
		if invite == nil || invite.status != "invite-accepted" || invite.access != "read-write" {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		target := strings.TrimSuffix(owner, "/") + "/" + strings.TrimPrefix(path, prefix)
		status := http.StatusCreated
		if _, ok := f.objects[target]; ok {
			status = http.StatusNoContent
		}
		f.objects[target] = append([]byte(nil), body...)
		w.WriteHeader(status)
		return true
	}
	for calendar := range f.calendars {
		prefix := strings.TrimSuffix(calendar, "/") + "/"
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		invite := f.invites[calendar][strictShareeFakeUsers[user].address]
		allowed := user == "alice" || invite != nil && invite.status == "invite-accepted" && invite.access == "read-write"
		if !allowed {
			if f.fault == "refused-write-mutation" {
				f.objects[path] = append([]byte(nil), body...)
			}
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		status := http.StatusCreated
		if _, ok := f.objects[path]; ok {
			status = http.StatusNoContent
		}
		f.objects[path] = append([]byte(nil), body...)
		w.WriteHeader(status)
		return true
	}
	return false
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
	delete(f.everShared, path)
	delete(f.removeSeen, path)
	for object := range f.objects {
		if strings.HasPrefix(object, strings.TrimSuffix(path, "/")+"/") {
			delete(f.objects, object)
		}
	}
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
	if r.Method == "POST" && (path == info.home || path == strings.TrimSuffix(info.home, "/")) {
		f.serveReply(w, r, user, body)
		return
	}
	if r.Method == "PUT" && f.serveObjectPut(w, user, path, body) {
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
		if f.serveObjectGet(w, user, path) {
			return
		}
		if f.calendars[path] {
			invite := f.invites[path][info.address]
			if user != "alice" && (invite == nil || invite.status != "invite-accepted") {
				w.WriteHeader(http.StatusForbidden)
			} else {
				w.WriteHeader(http.StatusOK)
			}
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
		delete(f.objects, path)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}
