package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"caldavtest/internal/ical"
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

type strictSharingFakePerUserKey struct {
	user     string
	calendar string
	space    string
	local    string
}

type strictSharingFakeObjectKey struct {
	user string
	path string
}

type strictSharingFakePerUserData struct {
	transp string
	alarm  string
}

type strictSharingFakeComponentData struct {
	transp string
	alarms [][]string
}

type strictSharingFakeDefaultCalendar struct {
	present bool
	href    string
}

type strictSharingNotificationFake struct {
	mu                 sync.Mutex
	fault              string
	calendars          map[string]bool
	calendarOwners     map[string]string
	defaultCalendars   map[string]strictSharingFakeDefaultCalendar
	collections        map[string]bool
	sharedOwners       map[string]bool
	mounts             map[string]bool
	mountOwners        map[string]string
	invites            map[string]*strictSharingFakeInvite
	notifications      map[string]strictSharingFakeNotification
	propertyOverrides  map[string]string
	notificationURLs   map[string]string
	principalCopies    map[string]string
	deadProperties     map[string]bool
	deadControls       map[string]string
	perUserProperties  map[strictSharingFakePerUserKey]string
	notifyChanges      map[strictSharingFakePerUserKey]bool
	notifyChangeCounts map[string]map[string]int
	objects            map[string][]byte
	perUserObjects     map[strictSharingFakeObjectKey]strictSharingFakePerUserData
	componentObjects   map[strictSharingFakeObjectKey]map[string]strictSharingFakeComponentData
	counter            int
	created            int
	sharePosts         int
	replyPosts         int
	documentReads      int
	putRequests        int
	mkcolRequests      int
	patchRequests      int
	objectPuts         int
	reportRequests     int
	copyRequests       int
	moveRequests       int
	unrelatedAdded     bool
	attendeeUpdated    bool
	dataDeleteRefused  bool
	dataDeleteIgnored  bool
}

type strictSharingNotificationSnapshot struct {
	calendars            int
	calendarOwners       int
	defaultCalendars     int
	defaultPresent       bool
	defaultHref          string
	collections          int
	sharedOwners         int
	mounts               int
	mountOwners          int
	invites              int
	notifications        int
	created              int
	sharePosts           int
	replyPosts           int
	documentReads        int
	putRequests          int
	mkcolRequests        int
	patchRequests        int
	objectPuts           int
	reportRequests       int
	propertyOverrides    int
	principalCopies      int
	deadProperties       int
	deadControls         int
	perUserProperties    int
	notifyChanges        int
	notifyChangeCounts   int
	objects              int
	perUserObjects       int
	componentObjects     int
	copyRequests         int
	moveRequests         int
	notificationURLAlice string
	notificationURLBob   string
}

func (f *strictSharingNotificationFake) strictSharingFakeProperty(user, body string) string {
	if strings.Contains(body, "displayname") {
		name := "Alice Example"
		if user == "bob" {
			name = "Bob Example"
		}
		return `<D:displayname>` + name + `</D:displayname>`
	}
	if strings.Contains(body, "notification-URL") {
		return `<CS:notification-URL xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>/notifications/` + user + `/</D:href></CS:notification-URL>`
	}
	if strings.Contains(body, "current-user-principal") {
		return `<D:current-user-principal><D:href>/principals/` + user + `/</D:href></D:current-user-principal>`
	}
	if strings.Contains(body, "calendar-user-address-set") {
		if f.fault == "attendee-owner-address-missing" && user == "alice" {
			return `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
		return `<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>mailto:` + user + `@example.test</D:href></C:calendar-user-address-set>`
	}
	if strings.Contains(body, "calendar-home-set") {
		return `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>/calendars/` + user + `/</D:href></C:calendar-home-set>`
	}
	if strings.Contains(body, "schedule-inbox-URL") {
		if f.fault == "scheduling-inbox-missing" && user == "bob" {
			return ""
		}
		return `<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>/inbox/` + user + `/</D:href></C:schedule-inbox-URL>`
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
		fault: fault, calendars: map[string]bool{}, calendarOwners: map[string]string{}, defaultCalendars: map[string]strictSharingFakeDefaultCalendar{}, collections: map[string]bool{}, sharedOwners: map[string]bool{}, mounts: map[string]bool{}, mountOwners: map[string]string{}, invites: map[string]*strictSharingFakeInvite{},
		propertyOverrides: map[string]string{}, notificationURLs: map[string]string{"alice": "/notifications/alice/", "bob": "/notifications/bob/"},
		principalCopies: map[string]string{}, deadProperties: map[string]bool{}, deadControls: map[string]string{},
		perUserProperties: map[strictSharingFakePerUserKey]string{}, notifyChanges: map[strictSharingFakePerUserKey]bool{}, notifyChangeCounts: map[string]map[string]int{}, objects: map[string][]byte{},
		perUserObjects: map[strictSharingFakeObjectKey]strictSharingFakePerUserData{}, componentObjects: map[strictSharingFakeObjectKey]map[string]strictSharingFakeComponentData{},
		notifications: map[string]strictSharingFakeNotification{
			"/notifications/alice/existing.xml": strictSharingFakeExistingNotification("alice"),
			"/notifications/bob/existing.xml":   strictSharingFakeExistingNotification("bob"),
		},
	}
	if fault == "preexisting-mount" || fault == "resource-preexisting" || fault == "recurrence-preexisting" {
		fake.mounts["/calendars/bob/existing-shared"] = true
		fake.mountOwners["/calendars/bob/existing-shared"] = "/calendars/alice/preexisting"
	}
	if fault == "scheduling-existing-default" {
		fake.calendars["/calendars/bob/existing-default"] = true
		fake.calendarOwners["/calendars/bob/existing-default"] = "bob"
		fake.defaultCalendars["/inbox/bob/"] = strictSharingFakeDefaultCalendar{present: true, href: "/calendars/bob/existing-default"}
	}
	return fake
}

func (f *strictSharingNotificationFake) snapshot() strictSharingNotificationSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	defaultCalendar := f.defaultCalendars["/inbox/bob/"]
	return strictSharingNotificationSnapshot{
		calendars: len(f.calendars), calendarOwners: len(f.calendarOwners), defaultCalendars: len(f.defaultCalendars), defaultPresent: defaultCalendar.present, defaultHref: defaultCalendar.href, collections: len(f.collections), sharedOwners: len(f.sharedOwners), mounts: len(f.mounts), mountOwners: len(f.mountOwners), invites: len(f.invites), notifications: len(f.notifications),
		created: f.created, sharePosts: f.sharePosts, replyPosts: f.replyPosts, documentReads: f.documentReads,
		putRequests: f.putRequests, mkcolRequests: f.mkcolRequests, patchRequests: f.patchRequests, objectPuts: f.objectPuts, reportRequests: f.reportRequests,
		propertyOverrides: len(f.propertyOverrides), principalCopies: len(f.principalCopies), deadProperties: len(f.deadProperties), deadControls: len(f.deadControls), perUserProperties: len(f.perUserProperties), notifyChanges: len(f.notifyChanges), notifyChangeCounts: len(f.notifyChangeCounts), objects: len(f.objects), perUserObjects: len(f.perUserObjects), componentObjects: len(f.componentObjects),
		copyRequests: f.copyRequests, moveRequests: f.moveRequests, notificationURLAlice: f.notificationURLs["alice"], notificationURLBob: f.notificationURLs["bob"],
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

func (f *strictSharingNotificationFake) notifyChangeEnabled(user, calendar string) bool {
	key := strictSharingFakePerUserKey{user: user, calendar: calendar, space: calendarserverNS, local: "notify-changes"}
	enabled, present := f.notifyChanges[key]
	if f.fault == "notify-disabled-ignored" {
		return true
	}
	return !present || enabled
}

func (f *strictSharingNotificationFake) resourceRich() bool {
	return strings.HasPrefix(f.fault, "resource-")
}

func (f *strictSharingNotificationFake) resourceStamp() string {
	if f.resourceRich() {
		if f.fault == "resource-root-time" {
			return "not-a-timestamp"
		}
		return time.Now().UTC().Format(time.RFC3339)
	}
	return "2026-02-03T04:05:06Z"
}

func (f *strictSharingNotificationFake) resourceChangedBy(actor string) string {
	if !f.resourceRich() {
		return ""
	}
	name := "Alice Example"
	first := "Alice"
	last := "Example"
	href := "/principals/alice/"
	if actor == "bob" {
		name = "Bob Example"
		first = "Bob"
		href = "/principals/bob/"
	}
	if f.fault == "resource-changed-by-name" {
		name = "Mallory Wrong"
	}
	if f.fault == "resource-changed-by-href" {
		href = "/principals/bob/"
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	if f.fault == "resource-changed-by-time" {
		stamp = "2000-01-01T00:00:00Z"
	}
	if f.fault == "resource-changed-by-zone" {
		stamp = time.Now().In(time.FixedZone("west", -5*60*60)).Format(time.RFC3339)
	}
	nameXML := `<CS:common-name>` + xmlEsc(name) + `</CS:common-name>`
	stampXML := `<CS:dtstamp>` + stamp + `</CS:dtstamp>`
	if f.fault == "resource-first-last" {
		nameXML = `<CS:first-name>` + first + `</CS:first-name><CS:last-name>` + last + `</CS:last-name>`
		stampXML = ""
	}
	return `<CS:changed-by>` + nameXML + stampXML + `<D:href>` + xmlEsc(href) + `</D:href></CS:changed-by>`
}

func (f *strictSharingNotificationFake) resourceDetails(objectPath, operation string) string {
	if !f.resourceRich() {
		return ""
	}
	if operation == "updated" {
		details := `<CS:content/>`
		if strings.HasSuffix(objectPath, "/event.ics") {
			property := "SUMMARY"
			parameter := ""
			if f.fault == "resource-changed-property" {
				property = "DTSTART"
			}
			if f.fault == "resource-changed-parameter" {
				parameter = `<CS:changed-parameter name="LANGUAGE"/>`
			}
			return details + `<CS:calendar-changes><CS:recurrence><CS:master/><CS:changes><CS:changed-property name="` + property + `">` + parameter + `</CS:changed-property><CS:changed-property name="LOCATION"><CS:changed-parameter name="LANGUAGE"/></CS:changed-property></CS:changes></CS:recurrence></CS:calendar-changes>`
		}
		recurrenceID := "20990202T090000Z"
		flag := "added"
		if f.fault == "resource-recurrence-id" {
			recurrenceID = "20990203T090000Z"
		}
		if f.fault == "resource-recurrence-flag" {
			flag = "removed"
		}
		return details + `<CS:calendar-changes><CS:recurrence><CS:recurrenceid>` + recurrenceID + `</CS:recurrenceid><CS:` + flag + `/></CS:recurrence></CS:calendar-changes>`
	}
	if operation != "deleted" {
		return ""
	}
	component := "VEVENT"
	summary := "Resource recurrence"
	next := "20990202T090000Z"
	more := strings.HasSuffix(objectPath, "/recurrence.ics")
	if strings.HasSuffix(objectPath, "/event.ics") {
		summary = "Resource event updated"
	}
	if f.fault == "resource-deleted-component" {
		component = "VTODO"
	}
	if f.fault == "resource-deleted-summary" {
		summary = "Wrong summary"
	}
	if f.fault == "resource-deleted-next" {
		next = "20990203T090000Z"
	}
	if f.fault == "resource-deleted-more" {
		more = true
	}
	details := `<CS:deleted-details><CS:deleted-component>` + component + `</CS:deleted-component><CS:deleted-summary>` + xmlEsc(summary) + `</CS:deleted-summary><CS:deleted-next-instance>` + next + `</CS:deleted-next-instance>`
	if more {
		details += `<CS:deleted-had-more-instances/>`
	}
	details += `</CS:deleted-details><CS:calendar-changes><CS:recurrence><CS:master/><CS:removed/></CS:recurrence></CS:calendar-changes>`
	return details
}

func (f *strictSharingNotificationFake) addResourceChange(actor, calendar, objectPath, operation string) {
	f.addResourceChangeBodies(actor, calendar, objectPath, operation, nil, nil)
}

func (f *strictSharingNotificationFake) addResourceChangeBodies(actor, calendar, objectPath, operation string, before, after []byte) {
	if !strings.Contains(calendar, "strict-sharing-notify-") || f.fault == "notify-enabled-missing" || f.fault == "notify-"+operation+"-missing" {
		return
	}
	owner := f.calendarOwners[calendar]
	if owner == "" {
		owner = "alice"
	}
	recipients := map[string]bool{}
	if actor != owner {
		recipients[owner] = true
	}
	if invite := f.invites[calendar]; invite != nil {
		inviteUser := "bob"
		if strings.Contains(invite.sharee, "alice") {
			inviteUser = "alice"
		}
		if actor != inviteUser {
			recipients[inviteUser] = true
		}
	}
	if f.fault == "notify-self-change" {
		recipients[actor] = true
	}
	if f.fault == "notify-actor-disabled-suppresses-other" && !f.notifyChangeEnabled(actor, calendar) {
		return
	}
	for recipient := range recipients {
		if !f.notifyChangeEnabled(recipient, calendar) {
			continue
		}
		if f.fault == "notify-collection" || f.fault == "notify-collection-wrong-count" || f.fault == "resource-collection" || f.fault == "resource-count-zero" || f.fault == "resource-count-delta" || f.fault == "resource-count-text" || f.fault == "resource-count-unrelated" {
			f.addCollectionResourceChange(recipient, calendar, operation)
			continue
		}
		f.counter++
		href := fmt.Sprintf("/notifications/%s/n-%d.xml", recipient, f.counter)
		objectHref := objectPath
		if (f.fault == "notify-mount-href" || f.fault == "resource-mount" || f.fault == "recurrence-mount") && recipient == "bob" {
			for mount, ownerCalendar := range f.mountOwners {
				if ownerCalendar == calendar {
					prefix := strings.TrimSuffix(calendar, "/") + "/"
					objectHref = strings.TrimSuffix(mount, "/") + "/" + strings.TrimPrefix(objectPath, prefix)
					break
				}
			}
		}
		if f.fault == "notify-wrong-href" {
			objectHref += "-wrong"
		}
		body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>` + f.resourceStamp() + `</CS:dtstamp><CS:resource-change><CS:` + operation + `><D:href>` + xmlEsc(objectHref) + `</D:href>` + f.resourceChangedBy(actor) + f.resourceNotificationDetails(objectPath, operation, before, after) + `</CS:` + operation + `></CS:resource-change></CS:notification>`
		propertyName := "resource-change"
		if f.fault == "resource-type-mismatch" {
			propertyName = "invite-notification"
		}
		property := `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:` + propertyName + `/></CS:notificationtype>`
		f.notifications[href] = strictSharingFakeNotification{body: body, property: property}
	}
}

func (f *strictSharingNotificationFake) addCollectionResourceChange(recipient, calendar, operation string) {
	key := recipient + "|" + calendar
	counts := f.notifyChangeCounts[key]
	if counts == nil {
		counts = map[string]int{}
	}
	counts[operation]++
	if f.fault == "resource-count-delta" {
		counts[operation]++
	}
	if f.fault == "resource-count-unrelated" && operation == "updated" {
		counts["created"]++
	}
	f.notifyChangeCounts[key] = counts
	href := ""
	for candidate, notification := range f.notifications {
		if strings.HasPrefix(candidate, "/notifications/"+recipient+"/") && strings.Contains(notification.body, "<CS:collection-changes>") && strings.Contains(notification.body, xmlEsc(calendar)) {
			href = candidate
			break
		}
	}
	if href == "" {
		f.counter++
		href = fmt.Sprintf("/notifications/%s/n-%d.xml", recipient, f.counter)
	}
	var children strings.Builder
	for _, candidate := range []string{"created", "updated", "deleted"} {
		count := counts[candidate]
		if f.fault == "notify-collection-wrong-count" && candidate == operation || f.fault == "resource-count-zero" && candidate == operation {
			count = 0
		}
		value := fmt.Sprintf("%d", count)
		if f.fault == "resource-count-text" && candidate == operation {
			value = "one"
		}
		if count > 0 || (f.fault == "notify-collection-wrong-count" || f.fault == "resource-count-zero" || f.fault == "resource-count-text") && candidate == operation {
			_, _ = fmt.Fprintf(&children, `<CS:child-%s>%s</CS:child-%s>`, candidate, value, candidate)
		}
	}
	body := `<CS:notification xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:dtstamp>` + f.resourceStamp() + `</CS:dtstamp><CS:resource-change><CS:collection-changes><D:href>` + xmlEsc(calendar) + `</D:href>` + f.resourceChangedBy("alice") + children.String() + `</CS:collection-changes></CS:resource-change></CS:notification>`
	property := `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:resource-change/></CS:notificationtype>`
	f.notifications[href] = strictSharingFakeNotification{body: body, property: property}
}

func strictSharingFakeUser(r *http.Request) string {
	user, _, _ := r.BasicAuth()
	if user == "bob" {
		return "bob"
	}
	return "alice"
}

func strictSharingFakeNotificationURLHref(href string) string {
	if href == "" {
		return ""
	}
	return `<CS:notification-URL xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + xmlEsc(href) + `</D:href></CS:notification-URL>`
}

func (f *strictSharingNotificationFake) notificationURLProperty(user string) string {
	return strictSharingFakeNotificationURLHref(f.notificationURLs[user])
}

func (f *strictSharingNotificationFake) servePrincipal(w http.ResponseWriter, r *http.Request, user string, body []byte) {
	path := r.URL.Path
	if href, ok := f.principalCopies[path]; ok {
		property := strictSharingFakeNotificationURLHref(href)
		if strings.Contains(string(body), "allprop") {
			property = `<D:displayname>principal copy</D:displayname>`
		}
		if strings.Contains(string(body), "notification-URL") && property == "" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop><CS:notification-URL xmlns:CS="%s"/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path), csNS)
			return
		}
		strictSharingFakeMultistatus(w, path, property)
		return
	}
	if strings.Contains(string(body), "allprop") {
		property := `<D:displayname>principal</D:displayname>`
		if f.fault == "principal-allprop-includes" || f.fault == "allprop-protection-includes" {
			property += f.notificationURLProperty(user)
		}
		strictSharingFakeMultistatus(w, "/principals/"+user+"/", property)
		return
	}
	if strings.Contains(string(body), "notification-URL") {
		property := f.notificationURLProperty(user)
		if f.fault == "notification-url-missing" || property == "" {
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/principals/%s/</D:href><D:propstat><D:prop><CS:notification-URL xmlns:CS="%s"/></D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat></D:response></D:multistatus>`, user, csNS)
			return
		}
		strictSharingFakeMultistatus(w, "/principals/"+user+"/", property)
		return
	}
	strictSharingFakeMultistatus(w, "/principals/"+user+"/", f.strictSharingFakeProperty(user, string(body)))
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
	capability := strings.Contains(path, "strict-sharing-capability-")
	capabilityControl := capability && (strings.HasSuffix(path, "-control") || f.fault == "capability-all-capable") && f.fault != "sharing-disabled"
	capabilityNegative := capability && !capabilityControl
	if capabilityControl && f.fault == "capability-control-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if capabilityControl && f.fault == "capability-control-ignored" {
		w.WriteHeader(http.StatusOK)
		return
	}
	capabilityMutation := capabilityNegative && (f.fault == "capability-share-accepted" || f.fault == "capability-refused-mutation")
	if capabilityNegative && !capabilityMutation {
		switch f.fault {
		case "capability-invite-only":
			f.counter++
			f.invites[path] = &strictSharingFakeInvite{uid: fmt.Sprintf("invite-%d", f.counter), calendar: path, sharee: "mailto:bob@example.test", status: "invite-noresponse", access: "read-write"}
		case "capability-mount-only":
			f.counter++
			mount := fmt.Sprintf("/calendars/bob/capability-mount-%d", f.counter)
			f.mounts[mount] = true
			f.mountOwners[mount] = path
		case "capability-owner-notification":
			f.addNotification("alice", "invite-reply", "invite-accepted", "capability-owner", path, "capability-owner")
		case "capability-sharee-notification":
			f.addNotification("bob", "invite-notification", "invite-noresponse", "capability-sharee", path, "")
		case "capability-modes-mutation":
			f.propertyOverrides[path+"|allowed-sharing-modes"] = `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-shared/></CS:allowed-sharing-modes>`
		}
		status := http.StatusForbidden
		if f.fault == "capability-high-level" {
			status = http.StatusMethodNotAllowed
		}
		if f.fault == "capability-ignored" {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		return
	}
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
			if f.fault == "instant-accepted" || f.fault == "instant-accepted-coalesce" || f.fault == "instant-accepted-property" || f.fault == "resource-instant" || f.fault == "recurrence-instant" {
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
		if !((f.fault == "ignore-accepted-update" && status == "invite-accepted") || (f.fault == "ignore-declined-update" && status == "invite-declined") || f.fault == "missing-notification" || f.fault == "capability-control-no-notification" && capabilityControl) {
			f.addNotification("bob", "invite-notification", status, invite.uid, path, "")
		}
		if (f.fault == "instant-accepted-property" || f.fault == "resource-instant" || f.fault == "recurrence-instant") && len(f.mountOwners) == 0 {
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
	if capabilityNegative && f.fault == "capability-refused-mutation" || capabilityControl && f.fault == "capability-control-refused-mutation" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.fault == "status-unknown-discarded" {
		delete(f.notifications, "/notifications/alice/unknown.xml")
	}
	if f.fault == "status-valid-mutation" {
		notification := strictSharingFakeExistingNotification("alice")
		notification.body = strings.Replace(notification.body, "Existing", "Changed", 1)
		f.notifications["/notifications/alice/existing.xml"] = notification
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
		if f.fault == "allprop-includes" || f.fault == "allprop-protection-includes" {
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

func strictSharingFakePatchRequest(body []byte) (string, bool, string) {
	root, err := strictParseXML(body)
	if err != nil {
		return "", false, ""
	}
	set := strictXMLFirst(root, davNamespace, "set")
	remove := strictXMLFirst(root, davNamespace, "remove")
	container := set
	if container == nil {
		container = remove
	}
	prop := strictXMLFirst(container, davNamespace, "prop")
	if prop == nil || len(prop.Children) != 1 {
		return "", false, ""
	}
	target := prop.Children[0]
	return target.Name.Local, set != nil, strictXMLText(strictXMLFirst(target, davNamespace, "href"))
}

func strictSharingFakeEmptyProperty(local string) string {
	return `<CS:` + local + ` xmlns:CS="` + csNS + `"/>`
}

func strictSharingFakeMutatedProperty(local string) string {
	switch local {
	case "invite":
		return `<CS:invite xmlns:CS="` + csNS + `" xmlns:D="DAV:"><CS:user><D:href>mailto:mutated@example.test</D:href></CS:user></CS:invite>`
	case "allowed-sharing-modes":
		return `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-published/></CS:allowed-sharing-modes>`
	case "shared-url":
		return `<CS:shared-url xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>/calendars/alice/mutated</D:href></CS:shared-url>`
	case "notificationtype":
		return `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:invite-reply/></CS:notificationtype>`
	}
	return ""
}

func (f *strictSharingNotificationFake) patchAction(path, local string) string {
	for _, prefix := range []string{"patch-accept-", "patch-mutation-"} {
		if !strings.HasPrefix(f.fault, prefix) {
			continue
		}
		target := strings.TrimPrefix(f.fault, prefix)
		if target == local || target == "owner-"+local && f.calendars[path] || target == "mount-"+local && f.mounts[path] {
			return strings.TrimSuffix(prefix, "-")
		}
	}
	return ""
}

func strictSharingFakeHighLevelPatch(w http.ResponseWriter, fault string) bool {
	if fault == "proppatch-ok" {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	if fault == "proppatch-high-level" {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:cannot-modify-protected-property/></D:error>`))
		return true
	}
	return false
}

func (f *strictSharingNotificationFake) servePatchCalendarResource(w http.ResponseWriter, path string, body []byte) {
	f.patchRequests++
	local, set, _ := strictSharingFakePatchRequest(body)
	if local == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if strictSharingFakeHighLevelPatch(w, f.fault) {
		return
	}
	if f.deadProperties[path+"|"+local] {
		value := ""
		if set {
			value = strictSharingFakeMutatedProperty(local)
		}
		f.propertyOverrides[path+"|"+local] = value
		strictSharingFakePatch(w, path, strictSharingFakeEmptyProperty(local), 200)
		return
	}
	action := f.patchAction(path, local)
	code := 403
	if action == "patch-accept" {
		code = 200
	}
	if action == "patch-mutation" {
		value := ""
		if set {
			value = strictSharingFakeMutatedProperty(local)
		}
		f.propertyOverrides[path+"|"+local] = value
	}
	strictSharingFakePatch(w, path, strictSharingFakeEmptyProperty(local), code)
}

func (f *strictSharingNotificationFake) servePatchPrincipal(w http.ResponseWriter, path, user string, body []byte) {
	f.patchRequests++
	local, set, href := strictSharingFakePatchRequest(body)
	if local != "notification-URL" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if strictSharingFakeHighLevelPatch(w, f.fault) {
		return
	}
	urls := f.notificationURLs
	key := user
	if _, ok := f.principalCopies[path]; ok {
		urls = f.principalCopies
		key = path
	}
	if f.deadProperties[path+"|"+local] {
		if set {
			if href == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			urls[key] = href
		} else if _, ok := f.principalCopies[path]; ok {
			f.principalCopies[path] = ""
		} else {
			delete(urls, key)
		}
		strictSharingFakePatch(w, path, strictSharingFakeEmptyProperty(local), 200)
		return
	}
	action := f.patchAction(path, local)
	writable := f.fault == "notification-url-writable" || f.fault == "copy-source-mutates-principal-notification-URL"
	code := 403
	if action == "patch-accept" || writable {
		code = 200
	}
	if action == "patch-mutation" || writable {
		if set {
			if href == "" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			urls[key] = href
		} else if _, ok := f.principalCopies[path]; ok {
			f.principalCopies[path] = ""
		} else {
			delete(urls, key)
		}
	}
	strictSharingFakePatch(w, path, strictSharingFakeEmptyProperty(local), code)
}

func (f *strictSharingNotificationFake) servePatchNotification(w http.ResponseWriter, path string, body []byte) {
	f.patchRequests++
	notification, ok := f.notifications[path]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if strictSharingFakeHighLevelPatch(w, f.fault) {
		return
	}
	local, set, _ := strictSharingFakePatchRequest(body)
	if f.deadProperties[path+"|"+local] {
		notification.property = ""
		if set {
			notification.property = strictSharingFakeMutatedProperty(local)
		}
		f.notifications[path] = notification
		strictSharingFakePatch(w, path, strictSharingFakeEmptyProperty(local), 200)
		return
	}
	action := f.patchAction(path, local)
	if action != "" {
		code := 403
		if action == "patch-accept" {
			code = 200
		}
		if action == "patch-mutation" {
			notification.property = ""
			if set {
				notification.property = strictSharingFakeMutatedProperty(local)
			}
			f.notifications[path] = notification
		}
		strictSharingFakePatch(w, path, strictSharingFakeEmptyProperty(local), code)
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

func strictSharingFakeTransferDestination(r *http.Request) (string, bool) {
	destination, err := url.Parse(strings.TrimSpace(r.Header.Get("Destination")))
	if err != nil || !destination.IsAbs() || destination.Host == "" || destination.Scheme != "http" && destination.Scheme != "https" || destination.Host != r.Host || destination.User != nil || destination.RawQuery != "" || destination.Fragment != "" {
		return "", false
	}
	path := destination.EscapedPath()
	if path == "" {
		path = "/"
	}
	return path, true
}

func (f *strictSharingNotificationFake) transferExists(path string) bool {
	if f.calendars[path] || f.collections[path] || f.mounts[path] {
		return true
	}
	if _, ok := f.notifications[path]; ok {
		return true
	}
	_, ok := f.principalCopies[path]
	return ok
}

func (f *strictSharingNotificationFake) transferKind(path, user string) string {
	switch {
	case f.calendars[path]:
		return "owner"
	case f.mounts[path]:
		return "mount"
	case f.notifications[path] != (strictSharingFakeNotification{}):
		return "notification"
	case path == "/principals/"+user || path == "/principals/"+user+"/":
		return "principal"
	default:
		if _, ok := f.principalCopies[path]; ok {
			return "principal"
		}
	}
	return ""
}

func (f *strictSharingNotificationFake) transferRefused(method, kind string) bool {
	name := strings.ToLower(method)
	if f.fault == "transfer-refused" || f.fault == name+"-refused" || f.fault == name+"-refused-"+kind {
		return true
	}
	if f.fault == "copy-refused-required" && method == "COPY" && kind != "principal" {
		return true
	}
	if f.fault == "copy-refused-mutation-owner" && method == "COPY" && kind == "owner" {
		return true
	}
	return f.fault == "principal-copy-refused" && method == "COPY" && kind == "principal"
}

func (f *strictSharingNotificationFake) transferDrop(method, kind, local string) bool {
	prefix := strings.ToLower(method) + "-drop-"
	if !strings.HasPrefix(f.fault, prefix) {
		return false
	}
	target := strings.TrimPrefix(f.fault, prefix)
	return target == kind+"-"+local || target == local
}

func (f *strictSharingNotificationFake) transferDead(method, kind, local string) bool {
	if f.fault == "dead-principal-notification-URL" && kind == "principal" && local == "notification-URL" {
		return true
	}
	prefix := strings.ToLower(method) + "-dead-"
	if !strings.HasPrefix(f.fault, prefix) {
		return false
	}
	target := strings.TrimPrefix(f.fault, prefix)
	return target == kind+"-"+local || target == local
}

func (f *strictSharingNotificationFake) transferSourceMutation(kind, local string) bool {
	return f.fault == "copy-source-mutates-"+kind+"-"+local
}

func (f *strictSharingNotificationFake) deleteTransferState(path, kind string) {
	delete(f.deadControls, path)
	switch kind {
	case "owner":
		delete(f.calendars, path)
		delete(f.sharedOwners, path)
		delete(f.invites, path)
	case "mount":
		delete(f.mounts, path)
		delete(f.mountOwners, path)
	case "notification":
		delete(f.notifications, path)
	case "principal":
		delete(f.principalCopies, path)
	}
	for key := range f.propertyOverrides {
		if strings.HasPrefix(key, path+"|") {
			delete(f.propertyOverrides, key)
		}
	}
	for key := range f.deadProperties {
		if strings.HasPrefix(key, path+"|") {
			delete(f.deadProperties, key)
		}
	}
}

func (f *strictSharingNotificationFake) cloneTransfer(method, source, destination, kind, user string) {
	locals := []string{}
	switch kind {
	case "owner":
		f.calendars[destination] = true
		if f.sharedOwners[source] {
			f.sharedOwners[destination] = true
		}
		locals = []string{"invite", "allowed-sharing-modes"}
		for _, local := range locals {
			body := `<CS:` + local + ` xmlns:CS="` + csNS + `"/>`
			f.propertyOverrides[destination+"|"+local] = f.ownerCalendarProperty(source, body)
		}
	case "mount":
		f.mounts[destination] = true
		f.mountOwners[destination] = f.mountOwners[source]
		locals = []string{"invite", "allowed-sharing-modes", "shared-url"}
		for _, local := range locals {
			if value, ok := f.propertyOverrides[source+"|"+local]; ok {
				f.propertyOverrides[destination+"|"+local] = value
			}
		}
	case "notification":
		f.notifications[destination] = f.notifications[source]
		locals = []string{"notificationtype"}
	case "principal":
		href := f.notificationURLs[user]
		if value, ok := f.principalCopies[source]; ok {
			href = value
		}
		f.principalCopies[destination] = href
		locals = []string{"notification-URL"}
	}
	for _, local := range locals {
		if f.transferDrop(method, kind, local) {
			switch kind {
			case "owner", "mount":
				f.propertyOverrides[destination+"|"+local] = ""
			case "notification":
				notification := f.notifications[destination]
				notification.property = ""
				f.notifications[destination] = notification
			case "principal":
				f.principalCopies[destination] = ""
			}
		}
		if f.transferDead(method, kind, local) {
			f.deadProperties[destination+"|"+local] = true
		}
		if method == "COPY" && f.transferSourceMutation(kind, local) {
			switch kind {
			case "owner", "mount":
				f.propertyOverrides[source+"|"+local] = strictSharingFakeMutatedProperty(local)
			case "notification":
				notification := f.notifications[source]
				notification.property = strictSharingFakeMutatedProperty(local)
				f.notifications[source] = notification
			case "principal":
				f.notificationURLs[user] = "/notifications/" + user + "/mutated/"
			}
		}
	}
}

func (f *strictSharingNotificationFake) sharedObject(user, path string) bool {
	if user == "alice" {
		return false
	}
	for mount := range f.mounts {
		if strings.HasPrefix(path, strings.TrimSuffix(mount, "/")+"/") {
			return true
		}
	}
	return false
}

func (f *strictSharingNotificationFake) moveObjectState(source, destination string) {
	f.objects[destination] = f.objects[source]
	delete(f.objects, source)
	for key, value := range f.perUserObjects {
		if key.path == source {
			delete(f.perUserObjects, key)
			key.path = destination
			f.perUserObjects[key] = value
		}
	}
	for key, value := range f.componentObjects {
		if key.path == source {
			delete(f.componentObjects, key)
			key.path = destination
			f.componentObjects[key] = value
		}
	}
}

func (f *strictSharingNotificationFake) serveObjectMove(w http.ResponseWriter, r *http.Request, user, source, destination string) bool {
	_, sourceObject, sourceOK := f.objectLocation(user, source)
	_, destinationObject, destinationOK := f.objectLocation(user, destination)
	if !sourceOK || !destinationOK {
		return false
	}
	_, exists := f.objects[sourceObject]
	if !exists {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if _, exists := f.objects[destinationObject]; exists {
		w.WriteHeader(http.StatusPreconditionFailed)
		return true
	}
	sourceCollection := source[:strings.LastIndex(source, "/")]
	destinationCollection := destination[:strings.LastIndex(destination, "/")]
	sharedMove := f.sharedObject(user, source) && sourceCollection != destinationCollection
	if sharedMove && f.fault != "scheduling-move-accepted" && f.fault != "readonly-move-accepted" {
		if f.fault == "scheduling-move-mutation" || f.fault == "readonly-move-mutation" {
			f.moveObjectState(sourceObject, destinationObject)
		}
		status := http.StatusForbidden
		if f.fault == "scheduling-high-level" || f.fault == "readonly-high-level" {
			status = http.StatusMethodNotAllowed
		}
		w.WriteHeader(status)
		return true
	}
	if !sharedMove && f.fault == "scheduling-move-control-refused" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	f.moveObjectState(sourceObject, destinationObject)
	w.WriteHeader(http.StatusCreated)
	return true
}

func (f *strictSharingNotificationFake) serveObjectCopy(w http.ResponseWriter, user, source, destination string) bool {
	_, sourceObject, sourceOK := f.objectLocation(user, source)
	destinationCalendar, destinationObject, destinationOK := f.objectLocation(user, destination)
	if !sourceOK || !destinationOK {
		return false
	}
	body, exists := f.objects[sourceObject]
	if !exists {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if _, exists := f.objects[destinationObject]; exists {
		w.WriteHeader(http.StatusPreconditionFailed)
		return true
	}
	owner := f.calendarOwners[destinationCalendar]
	if owner == "" {
		owner = "alice"
	}
	invite := f.invites[destinationCalendar]
	readonly := user != owner && invite != nil && invite.access == "read"
	if readonly && f.fault != "readonly-copy-accepted" && f.fault != "readonly-copy-mutation" {
		status := http.StatusForbidden
		if f.fault == "readonly-high-level" {
			status = http.StatusMethodNotAllowed
		}
		w.WriteHeader(status)
		return true
	}
	f.objects[destinationObject] = body
	if readonly && f.fault == "readonly-copy-mutation" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	w.WriteHeader(http.StatusCreated)
	return true
}

func (f *strictSharingNotificationFake) serveTransfer(w http.ResponseWriter, r *http.Request, user, source string) {
	if r.Method == "COPY" {
		f.copyRequests++
	} else {
		f.moveRequests++
	}
	destination, ok := strictSharingFakeTransferDestination(r)
	if !ok || r.Header.Get("Overwrite") != "F" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	kind := f.transferKind(source, user)
	if kind == "" {
		if r.Method == "MOVE" && f.serveObjectMove(w, r, user, source, destination) {
			return
		}
		if r.Method == "COPY" && f.serveObjectCopy(w, user, source, destination) {
			return
		}
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if kind != "notification" {
		wantDepth := "infinity"
		if r.Method == "COPY" {
			wantDepth = "0"
		}
		if r.Header.Get("Depth") != wantDepth {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	if f.transferExists(destination) {
		w.WriteHeader(http.StatusPreconditionFailed)
		return
	}
	if f.transferRefused(r.Method, kind) {
		if f.fault == "copy-refused-mutation-owner" && r.Method == "COPY" && kind == "owner" {
			f.cloneTransfer(r.Method, source, destination, kind, user)
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	f.cloneTransfer(r.Method, source, destination, kind, user)
	if r.Method == "MOVE" && f.fault != "move-source-remains" && f.fault != "move-source-remains-"+kind {
		f.deleteTransferState(source, kind)
	}
	w.WriteHeader(http.StatusCreated)
}

func (f *strictSharingNotificationFake) ownerCalendarProperty(path, body string) string {
	if strings.Contains(body, "allprop") {
		property := `<D:displayname>calendar</D:displayname>`
		if f.fault == "calendar-allprop-includes" || f.fault == "allprop-protection-includes" {
			property += f.ownerCalendarProperty(path, `<CS:invite xmlns:CS="`+csNS+`"/><CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/>`)
		}
		return property
	}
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
		if override, ok := f.propertyOverrides[path+"|allowed-sharing-modes"]; ok {
			property += override
		} else {
			capability := strings.Contains(path, "strict-sharing-capability-")
			modesAbsent := capability && strings.HasSuffix(path, "-modes-absent")
			modes := `<CS:can-be-shared/>`
			if capability {
				switch {
				case strings.HasSuffix(path, "-empty"):
					modes = ""
				case strings.HasSuffix(path, "-publish-only"):
					modes = `<CS:can-be-published/>`
				case modesAbsent:
					modes = ""
				}
				if f.fault == "capability-invalid-modes" {
					modes += `<CS:can-be-shared/><CS:can-be-shared/>`
				}
				if f.fault == "capability-all-capable" {
					modes = `<CS:can-be-shared/>`
					modesAbsent = false
				}
				if f.fault == "sharing-disabled" && strings.HasSuffix(path, "-control") {
					modes = ""
				}
			} else {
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
			}
			if !modesAbsent {
				property += `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `">` + modes + `</CS:allowed-sharing-modes>`
			}
		}
	}
	if strings.Contains(body, "invite") {
		if override, ok := f.propertyOverrides[path+"|invite"]; ok {
			property += override
		} else if invite := f.invites[path]; invite != nil {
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
	if override, ok := f.propertyOverrides[path+"|shared-url"]; ok {
		property += override
	} else if f.fault != "shared-url-missing" {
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
	if override, ok := f.propertyOverrides[path+"|invite"]; ok {
		property += override
	} else if f.fault != "mount-invite-missing" {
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
	if override, ok := f.propertyOverrides[path+"|allowed-sharing-modes"]; ok {
		property += override
	} else if f.fault != "mount-modes-absent" {
		property += `<CS:allowed-sharing-modes xmlns:CS="` + csNS + `"><CS:can-be-shared/></CS:allowed-sharing-modes>`
	}
	return property
}

func (f *strictSharingNotificationFake) serveMountPropfind(w http.ResponseWriter, path string, body []byte) {
	if strings.Contains(string(body), "allprop") {
		property := `<D:displayname>mount</D:displayname>`
		if f.fault == "mount-allprop-includes" || f.fault == "allprop-protection-includes" {
			property += f.mountProperty(path)
		}
		strictSharingFakeMultistatus(w, path, property)
		return
	}
	strictSharingFakeMultistatus(w, path, f.mountProperty(path))
}

func (f *strictSharingNotificationFake) serveHome(w http.ResponseWriter) {
	hrefs := make([]string, 0)
	for href := range f.mounts {
		if strings.HasPrefix(href, "/calendars/bob/") {
			hrefs = append(hrefs, href)
		}
	}
	for href, owner := range f.calendarOwners {
		if owner == "bob" && f.calendars[href] && strings.HasPrefix(href, "/calendars/bob/") {
			hrefs = append(hrefs, href)
		}
	}
	sort.Strings(hrefs)
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for _, href := range hrefs {
		property := f.mountProperty(href)
		if f.calendars[href] {
			property = f.ownerCalendarProperty(href, `<D:resourcetype/><CS:allowed-sharing-modes xmlns:CS="`+csNS+`"/><CS:invite xmlns:CS="`+csNS+`"/>`)
		}
		_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(href), property)
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func strictSharingFakeDeadControl(body []byte) (string, bool) {
	root, err := strictParseXML(body)
	if err != nil {
		return "", false
	}
	set := strictXMLFirst(root, davNamespace, "set")
	prop := strictXMLFirst(set, davNamespace, "prop")
	for _, child := range strictXMLChildren(prop, testNamespace, "sharing-transfer-probe") {
		return strictXMLText(child), true
	}
	return "", false
}

func (f *strictSharingNotificationFake) serveDeadControlPropfind(w http.ResponseWriter, path string) {
	value := f.deadControls[path]
	property := `<X:sharing-transfer-probe xmlns:X="` + testNamespace + `"/>`
	status := "HTTP/1.1 404 Not Found"
	if value != "" {
		property = `<X:sharing-transfer-probe xmlns:X="` + testNamespace + `">` + xmlEsc(value) + `</X:sharing-transfer-probe>`
		status = "HTTP/1.1 200 OK"
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>%s</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path), property, status)
}

func strictSharingFakePerUserName(name strictSharingPropertyName) bool {
	if name.space == davNamespace && name.local == "displayname" || name.space == caldavNamespace && (name.local == "calendar-description" || name.local == "schedule-calendar-transp") || name.space == appleICALNamespace && name.local == "calendar-color" || name.space == calendarserverNS && name.local == "notify-changes" {
		return true
	}
	return name.space == davNamespace && name.local == "resourcetype"
}

func strictSharingFakePerUserTarget(body []byte) (strictSharingPropertyName, bool, string, bool) {
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace {
		return strictSharingPropertyName{}, false, "", false
	}
	var prop *strictXMLNode
	set := false
	switch root.Name.Local {
	case "propfind":
		prop = strictXMLFirst(root, davNamespace, "prop")
	case "propertyupdate":
		setNode := strictXMLFirst(root, davNamespace, "set")
		removeNode := strictXMLFirst(root, davNamespace, "remove")
		container := setNode
		set = setNode != nil
		if container == nil {
			container = removeNode
		}
		prop = strictXMLFirst(container, davNamespace, "prop")
	default:
		return strictSharingPropertyName{}, false, "", false
	}
	if prop == nil || len(prop.Children) != 1 {
		return strictSharingPropertyName{}, false, "", false
	}
	target := prop.Children[0]
	name := strictSharingPropertyName{space: target.Name.Space, local: target.Name.Local}
	if !strictSharingFakePerUserName(name) {
		return strictSharingPropertyName{}, false, "", false
	}
	value := strictXMLText(target)
	if name.space == caldavNamespace && name.local == "schedule-calendar-transp" && set {
		value = ""
		if len(target.Children) == 1 {
			value = target.Children[0].Name.Local
		}
	}
	if name.space == calendarserverNS && name.local == "notify-changes" && set {
		value = ""
		if len(target.Children) == 1 {
			value = target.Children[0].Name.Local
		}
	}
	return name, set, value, true
}

func strictSharingFakePerUserXML(name strictSharingPropertyName, value string) string {
	prefix := "CS"
	namespace := calendarserverNS
	switch name.space {
	case davNamespace:
		prefix, namespace = "D", davNamespace
	case caldavNamespace:
		prefix, namespace = "C", caldavNamespace
	case appleICALNamespace:
		prefix, namespace = "ICAL", appleICALNamespace
	}
	if value == "" {
		return `<` + prefix + `:` + name.local + ` xmlns:` + prefix + `="` + namespace + `"/>`
	}
	if name.space == caldavNamespace && name.local == "schedule-calendar-transp" && (value == "opaque" || value == "transparent") {
		return `<` + prefix + `:` + name.local + ` xmlns:` + prefix + `="` + namespace + `"><` + prefix + `:` + value + `/></` + prefix + `:` + name.local + `>`
	}
	return `<` + prefix + `:` + name.local + ` xmlns:` + prefix + `="` + namespace + `">` + xmlEsc(value) + `</` + prefix + `:` + name.local + `>`
}

func strictSharingFakeNotifyChangesXML(value string) string {
	if value == "" {
		return `<CS:notify-changes xmlns:CS="` + csNS + `"/>`
	}
	return `<CS:notify-changes xmlns:CS="` + csNS + `"><CS:` + value + `/></CS:notify-changes>`
}

func strictSharingFakePerUserResponse(w http.ResponseWriter, path, property string, code int) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 %d %s</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path), property, code, http.StatusText(code))
}

func strictSharingFakePerUserDuplicateResponse(w http.ResponseWriter, path, property string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 403 Forbidden</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path), property, property)
}

func (f *strictSharingNotificationFake) servePerUserProperty(w http.ResponseWriter, r *http.Request, user, path string, body []byte) bool {
	if r.Method != "PROPFIND" && r.Method != "PROPPATCH" || !f.calendars[path] && !f.mounts[path] {
		return false
	}
	name, set, value, ok := strictSharingFakePerUserTarget(body)
	if !ok || name.local == "resourcetype" && r.Method != "PROPPATCH" {
		return false
	}
	owner := path
	if f.mounts[path] {
		owner = f.mountOwners[path]
	}
	key := strictSharingFakePerUserKey{user: user, calendar: owner, space: name.space, local: name.local}
	if f.fault == "per-user-shared-value" {
		key.user = "shared"
	}
	if name.space == calendarserverNS && name.local == "notify-changes" {
		f.serveNotifyChanges(w, r, user, path, owner, key, set, value)
		return true
	}
	if r.Method == "PROPFIND" {
		stored, present := f.perUserProperties[key]
		code := http.StatusNotFound
		property := strictSharingFakePerUserXML(name, "")
		if present {
			code = http.StatusOK
			property = strictSharingFakePerUserXML(name, stored)
			if f.fault == "per-user-wrong-namespace" && name.local == "calendar-color" {
				property = `<CS:calendar-color xmlns:CS="` + calendarserverNS + `">` + xmlEsc(stored) + `</CS:calendar-color>`
			}
		}
		strictSharingFakePerUserResponse(w, path, property, code)
		return true
	}
	f.patchRequests++
	if name.local == "resourcetype" {
		code := http.StatusForbidden
		if f.fault == "per-user-live-per-user" {
			code = http.StatusOK
		}
		strictSharingFakePatch(w, path, strictSharingFakePerUserXML(name, ""), code)
		return true
	}
	store := func() {
		stored := value
		if f.fault == "per-user-wrong-value" {
			stored = "wrong"
		}
		f.perUserProperties[key] = stored
		if f.fault == "per-user-sharee-overwrites-owner" && user == "bob" {
			ownerKey := key
			ownerKey.user = "alice"
			f.perUserProperties[ownerKey] = stored
		}
	}
	if f.fault == "per-user-high-level-success" {
		store()
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	if f.fault == "per-user-duplicate-propstat" {
		store()
		strictSharingFakePerUserDuplicateResponse(w, path, strictSharingFakePerUserXML(name, ""))
		return true
	}
	code := http.StatusOK
	if f.fault == "per-user-readonly-refused" && user == "bob" && f.invites[owner] != nil && f.invites[owner].access == "read" {
		code = http.StatusForbidden
	}
	if f.fault == "per-user-refused-mutation" {
		code = http.StatusForbidden
	}
	if code == http.StatusOK || f.fault == "per-user-refused-mutation" {
		store()
	}
	strictSharingFakePatch(w, path, strictSharingFakePerUserXML(name, ""), code)
	return true
}

func (f *strictSharingNotificationFake) serveNotifyChanges(w http.ResponseWriter, r *http.Request, user, path, owner string, key strictSharingFakePerUserKey, set bool, value string) {
	if r.Method == "PROPFIND" {
		enabled, present := f.notifyChanges[key]
		code := http.StatusNotFound
		property := strictSharingFakeNotifyChangesXML("")
		if present {
			code = http.StatusOK
			value := "false"
			if enabled {
				value = "true"
			}
			property = strictSharingFakeNotifyChangesXML(value)
		}
		strictSharingFakePerUserResponse(w, path, property, code)
		return
	}
	f.patchRequests++
	code := http.StatusOK
	if set && value != "true" && value != "false" {
		code = http.StatusBadRequest
	}
	if f.fault == "notify-property-refused" || f.fault == "notify-property-refused-mutation" || f.fault == "notify-remove-refused" && !set || f.fault == "notify-readonly-refused" && user == "bob" && f.invites[owner] != nil && f.invites[owner].access == "read" {
		code = http.StatusForbidden
	}
	store := func() {
		storeKey := key
		if f.fault == "notify-property-cross-user" {
			if user == "alice" {
				storeKey.user = "bob"
			} else {
				storeKey.user = "alice"
			}
		}
		if !set {
			delete(f.notifyChanges, storeKey)
			return
		}
		enabled := value == "true"
		if f.fault == "notify-property-wrong-value" {
			enabled = !enabled
		}
		f.notifyChanges[storeKey] = enabled
	}
	if code == http.StatusOK || f.fault == "notify-property-refused-mutation" {
		store()
	}
	propertyValue := ""
	if set {
		propertyValue = value
	}
	strictSharingFakePatch(w, path, strictSharingFakeNotifyChangesXML(propertyValue), code)
}

func (f *strictSharingNotificationFake) deletePerUserProperties(path, user string) {
	owner := path
	if f.mounts[path] {
		owner = f.mountOwners[path]
	}
	for key := range f.perUserProperties {
		if key.calendar == owner && (owner == path || key.user == user || key.user == "shared") {
			delete(f.perUserProperties, key)
		}
	}
	for key := range f.notifyChanges {
		if key.calendar == owner && (owner == path || key.user == user || key.user == "shared") {
			delete(f.notifyChanges, key)
		}
	}
}

func strictSharingFakeSerialize(lines []string) []byte {
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return ical.Serialize(lines)
}

func strictSharingFakeSharedICal(body []byte) []byte {
	var out []string
	alarmDepth := 0
	for _, line := range ical.Unfold(string(body)) {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if strings.HasPrefix(upper, "BEGIN:VALARM") {
			alarmDepth++
			continue
		}
		if alarmDepth != 0 {
			if strings.HasPrefix(upper, "END:VALARM") {
				alarmDepth--
			}
			continue
		}
		if strings.HasPrefix(upper, "TRANSP:") {
			continue
		}
		out = append(out, line)
	}
	return strictSharingFakeSerialize(out)
}

func strictSharingFakePerUserICal(body []byte) strictSharingFakePerUserData {
	data := strictSharingFakePerUserData{}
	inAlarm := false
	for _, line := range ical.Unfold(string(body)) {
		upper := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(upper, "BEGIN:VALARM"):
			inAlarm = true
		case strings.HasPrefix(upper, "END:VALARM"):
			inAlarm = false
		case inAlarm && strings.HasPrefix(upper, "DESCRIPTION:") && data.alarm == "":
			data.alarm = line
		case !inAlarm && strings.HasPrefix(upper, "TRANSP:") && data.transp == "":
			data.transp = line
		}
	}
	return data
}

func strictSharingFakeRenderICal(base []byte, data strictSharingFakePerUserData) []byte {
	if data.transp == "" && data.alarm == "" {
		return append([]byte(nil), base...)
	}
	var out []string
	for _, line := range ical.Unfold(string(base)) {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if upper == "END:VEVENT" && data.alarm != "" {
			out = append(out, "BEGIN:VALARM", "ACTION:DISPLAY", data.alarm, "TRIGGER:-PT15M", "END:VALARM")
		}
		out = append(out, line)
		if strings.HasPrefix(upper, "SUMMARY:") && data.transp != "" {
			out = append(out, data.transp)
		}
	}
	return strictSharingFakeSerialize(out)
}

func strictSharingFakeComponentICal(body []byte) map[string]strictSharingFakeComponentData {
	lines := ical.Unfold(string(body))
	frames := strictAllowedChangeFrames(lines)
	components := map[string]strictSharingFakeComponentData{}
	for _, frame := range frames {
		if frame.name != "VEVENT" {
			continue
		}
		data := strictSharingFakeComponentData{}
		alarmDepth := 0
		for i := frame.start + 1; i < frame.end; i++ {
			upper := strings.ToUpper(strings.TrimSpace(lines[i]))
			if strings.HasPrefix(upper, "BEGIN:VALARM") {
				alarmDepth++
				continue
			}
			if strings.HasPrefix(upper, "END:VALARM") {
				alarmDepth--
				continue
			}
			if alarmDepth == 0 && strings.HasPrefix(upper, "TRANSP:") && data.transp == "" {
				data.transp = lines[i]
			}
		}
		for _, alarm := range frames {
			if alarm.name == "VALARM" && alarm.start > frame.start && alarm.end < frame.end {
				data.alarms = append(data.alarms, append([]string(nil), lines[alarm.start:alarm.end+1]...))
			}
		}
		components[frame.recurrenceID] = data
	}
	return components
}

func strictSharingFakeRenderComponents(base []byte, components map[string]strictSharingFakeComponentData) []byte {
	var out []string
	recurrenceID := ""
	inEvent := false
	for _, line := range ical.Unfold(string(base)) {
		upper := strings.ToUpper(strings.TrimSpace(line))
		if upper == "BEGIN:VEVENT" {
			recurrenceID = ""
			inEvent = true
		}
		if inEvent && strings.HasPrefix(upper, "RECURRENCE-ID") {
			_, value, _ := strictAllowedChangeLineProperty(line)
			recurrenceID = strings.TrimSpace(value)
		}
		data := components[recurrenceID]
		if upper == "END:VEVENT" {
			for _, alarm := range data.alarms {
				out = append(out, alarm...)
			}
			inEvent = false
		}
		out = append(out, line)
		if inEvent && strings.HasPrefix(upper, "SUMMARY:") && data.transp != "" {
			out = append(out, data.transp)
		}
	}
	return strictSharingFakeSerialize(out)
}

func strictSharingFakeDropRecurrence(body []byte, recurrenceID string) []byte {
	lines := ical.Unfold(string(body))
	drop := map[int]bool{}
	for _, frame := range strictAllowedChangeFrames(lines) {
		if frame.name != "VEVENT" || frame.recurrenceID == "" || recurrenceID != "" && frame.recurrenceID != recurrenceID {
			continue
		}
		for i := frame.start; i <= frame.end; i++ {
			drop[i] = true
		}
	}
	var out []string
	for i, line := range lines {
		if !drop[i] {
			out = append(out, line)
		}
	}
	return strictSharingFakeSerialize(out)
}

func strictSharingFakeDropOverride(body []byte) []byte {
	return strictSharingFakeDropRecurrence(body, "")
}

func (f *strictSharingNotificationFake) objectLocation(user, path string) (string, string, bool) {
	for calendar := range f.calendars {
		prefix := strings.TrimSuffix(calendar, "/") + "/"
		if !strings.HasPrefix(path, prefix) {
			continue
		}
		owner := f.calendarOwners[calendar]
		if owner == "" {
			owner = "alice"
		}
		if user != owner && f.invites[calendar] == nil {
			return "", "", false
		}
		return calendar, path, true
	}
	for mount, calendar := range f.mountOwners {
		if !f.mounts[mount] {
			continue
		}
		prefix := strings.TrimSuffix(mount, "/") + "/"
		if strings.HasPrefix(path, prefix) {
			return calendar, strings.TrimSuffix(calendar, "/") + "/" + strings.TrimPrefix(path, prefix), true
		}
	}
	return "", "", false
}

func strictSharingFakeCloneComponents(components map[string]strictSharingFakeComponentData) map[string]strictSharingFakeComponentData {
	clone := map[string]strictSharingFakeComponentData{}
	for recurrenceID, data := range components {
		clone[recurrenceID] = data
	}
	return clone
}

func (f *strictSharingNotificationFake) renderObject(user, path string, base []byte) []byte {
	key := strictSharingFakeObjectKey{user: user, path: path}
	components, ok := f.componentObjects[key]
	calendarFault := strings.HasPrefix(f.fault, "calendar9-") || strings.HasPrefix(f.fault, "attendee-") || strings.HasPrefix(f.fault, "data-")
	if !ok && !calendarFault {
		data := f.perUserObjects[key]
		return strictSharingFakeRenderICal(base, data)
	}
	components = strictSharingFakeCloneComponents(components)
	otherUser := "alice"
	if user == "alice" {
		otherUser = "bob"
	}
	other := f.componentObjects[strictSharingFakeObjectKey{user: otherUser, path: path}]
	switch f.fault {
	case "calendar9-owner-transp-leak":
		if user == "bob" {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.transp = data.transp
				components[recurrenceID] = current
			}
		}
	case "calendar9-owner-alarm-propagation":
		if user == "bob" {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.alarms = append(current.alarms, data.alarms...)
				components[recurrenceID] = current
			}
		}
	case "calendar9-sharee-transp-leak":
		if user == "alice" {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.transp = data.transp
				components[recurrenceID] = current
			}
		}
	case "calendar9-sharee-alarm-leak":
		if user == "alice" {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.alarms = data.alarms
				components[recurrenceID] = current
			}
		}
	case "attendee-owner-transp-leak":
		if user == "bob" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.transp = data.transp
				components[recurrenceID] = current
			}
		}
	case "attendee-sharee-transp-leak":
		if user == "alice" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.transp = data.transp
				components[recurrenceID] = current
			}
		}
	case "attendee-sharee-alarm-leak":
		if user == "alice" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.alarms = data.alarms
				components[recurrenceID] = current
			}
		}
	case "attendee-own-alarm-loss":
		if user == "bob" && f.attendeeUpdated {
			for recurrenceID, current := range components {
				current.alarms = nil
				components[recurrenceID] = current
			}
		}
	case "attendee-owner-alarm-propagation":
		if user == "bob" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.alarms = append(current.alarms, data.alarms...)
				components[recurrenceID] = current
			}
		}
	case "data-owner-transp-leak":
		if user == "bob" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.transp = data.transp
				components[recurrenceID] = current
			}
		}
	case "data-sharee-transp-leak":
		if user == "alice" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.transp = data.transp
				components[recurrenceID] = current
			}
		}
	case "data-sharee-alarm-leak":
		if user == "alice" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.alarms = data.alarms
				components[recurrenceID] = current
			}
		}
	case "data-own-alarm-loss":
		if user == "bob" && f.attendeeUpdated {
			for recurrenceID, current := range components {
				current.alarms = nil
				components[recurrenceID] = current
			}
		}
	case "data-owner-alarm-propagation":
		if user == "bob" && f.attendeeUpdated {
			for recurrenceID, data := range other {
				current := components[recurrenceID]
				current.alarms = append(current.alarms, data.alarms...)
				components[recurrenceID] = current
			}
		}
	}
	document := strictSharingFakeRenderComponents(base, components)
	if f.fault == "data-owner-shared-mutation" && user == "alice" && f.attendeeUpdated {
		document = strictSharingFakeSetProperty(document, "SUMMARY", "Owner stale")
	}
	if f.fault == "calendar9-roundtrip-loss" && user == "bob" {
		document = strictSharingFakeDropRecurrence(document, "20260203T090000Z")
	}
	if f.fault == "calendar9-eliminate-redundant" && user == "bob" && !ok {
		document = strictSharingFakeDropRecurrence(document, "20260203T090000Z")
	}
	if f.fault == "calendar9-shared-override-loss" && user == "bob" {
		document = strictSharingFakeDropRecurrence(document, "20260204T090000Z")
	}
	return document
}

func (f *strictSharingNotificationFake) serveObjectGet(w http.ResponseWriter, user, path string) bool {
	_, objectPath, ok := f.objectLocation(user, path)
	if !ok {
		return false
	}
	base, ok := f.objects[objectPath]
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	renderUser := user
	if f.fault == "isolation-get-leak" && user == "bob" {
		renderUser = "alice"
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(f.renderObject(renderUser, objectPath, base))
	return true
}

func strictSharingFakeHasAttendee(body []byte, address string) bool {
	for _, property := range strictICalProperties(body, "ATTENDEE") {
		if strings.EqualFold(strings.TrimSpace(property.Value), address) {
			return true
		}
	}
	return false
}

func strictSharingFakeSetProperty(body []byte, name, value string) []byte {
	lines := ical.Unfold(string(body))
	for i, line := range lines {
		property, _, _ := strictAllowedChangeLineProperty(line)
		if property == strings.ToUpper(name) {
			lines[i] = strings.ToUpper(name) + ":" + value
		}
	}
	return strictSharingFakeSerialize(lines)
}

func (f *strictSharingNotificationFake) serveObjectPut(w http.ResponseWriter, user, path string, body []byte) bool {
	calendar, objectPath, ok := f.objectLocation(user, path)
	if !ok {
		return false
	}
	f.objectPuts++
	base, exists := f.objects[objectPath]
	shared := strictSharingFakeSharedICal(body)
	changed := !exists || string(shared) != string(base)
	data := strictSharingFakePerUserICal(body)
	status := http.StatusCreated
	if exists {
		status = http.StatusNoContent
	}
	key := strictSharingFakeObjectKey{user: user, path: objectPath}
	if strings.Contains(calendar, "strict-sharing-notify-") && f.fault == "notify-operation-refused" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if strings.Contains(calendar, "strict-sharing-notify-recurrence-matrix") && (f.fault == "recurrence-orphan-refused" || f.fault == "recurrence-orphan-mutation") {
		components, _ := strictSharingResourceChangeComponents(body)
		orphan := len(components) == 1
		for key := range components {
			orphan = orphan && key != ""
		}
		if exists && orphan {
			if f.fault == "recurrence-orphan-mutation" {
				f.objects[objectPath] = shared
			}
			w.WriteHeader(http.StatusForbidden)
			return true
		}
	}
	owner := f.calendarOwners[calendar]
	if owner == "" {
		owner = "alice"
	}
	if user == owner {
		if !exists {
			f.attendeeUpdated = false
		}
		f.objects[objectPath] = shared
		f.perUserObjects[key] = data
		f.componentObjects[key] = strictSharingFakeComponentICal(body)
		if changed {
			operation := "updated"
			if !exists {
				operation = "created"
			}
			f.addResourceChangeBodies(user, calendar, objectPath, operation, base, shared)
		}
		w.WriteHeader(status)
		return true
	}
	invite := f.invites[calendar]
	if invite == nil {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if invite.access == "read-write" && !exists && f.fault == "data-create-refused" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if invite.access == "read-write" && exists && changed && f.fault == "data-update-refused" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	store := func() {
		if changed {
			f.objects[objectPath] = shared
		}
		f.perUserObjects[key] = data
		f.componentObjects[key] = strictSharingFakeComponentICal(body)
	}
	organizer := ""
	if properties := strictICalProperties(body, "ORGANIZER"); len(properties) > 0 {
		organizer = strings.TrimSpace(properties[0].Value)
	}
	if organizer != "" && organizer != "mailto:alice@example.test" && f.fault != "scheduling-organizer-accepted" {
		if f.fault == "scheduling-organizer-mutation" {
			store()
		}
		if f.fault == "scheduling-notification-mutation" {
			f.addNotification("bob", "invite-notification", "invite-noresponse", "scheduling-mutation", calendar, "")
		}
		status := http.StatusForbidden
		if f.fault == "scheduling-high-level" {
			status = http.StatusMethodNotAllowed
		}
		w.WriteHeader(status)
		return true
	}
	if f.fault == "scheduling-organizer-control-refused" && organizer == "mailto:alice@example.test" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if changed && invite.access == "read" {
		if f.fault == "isolation-readonly-shared-accepted" || f.fault == "readonly-create-accepted" && !exists || f.fault == "readonly-overwrite-accepted" && exists {
			store()
			w.WriteHeader(status)
			return true
		}
		if f.fault == "readonly-create-ignored" && !exists || f.fault == "readonly-update-ignored" && exists {
			w.WriteHeader(status)
			return true
		}
		if f.fault == "isolation-shared-mutation-refused" || f.fault == "readonly-create-mutation" && !exists || f.fault == "readonly-overwrite-mutation" && exists {
			f.objects[objectPath] = shared
		}
		refusalStatus := http.StatusForbidden
		if f.fault == "readonly-high-level" {
			refusalStatus = http.StatusMethodNotAllowed
		}
		w.WriteHeader(refusalStatus)
		return true
	}
	if !changed && invite.access == "read" && f.fault == "isolation-readonly-peruser-refused" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	sharedChange := changed && invite.access == "read-write"
	baseHasSharee := sharedChange && strictSharingFakeHasAttendee(base, "mailto:bob@example.test")
	bodyHasSharee := sharedChange && strictSharingFakeHasAttendee(body, "mailto:bob@example.test")
	if sharedChange && (f.fault == "attendee-partstat-refused" && baseHasSharee && bodyHasSharee || f.fault == "attendee-add-refused" && !baseHasSharee && bodyHasSharee) {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if sharedChange && !exists && f.fault == "data-create-ignored" {
		w.WriteHeader(http.StatusCreated)
		return true
	}
	if sharedChange {
		f.attendeeUpdated = true
	}
	if sharedChange && (f.fault == "attendee-update-ignored" || f.fault == "data-update-ignored" && exists) {
		f.perUserObjects[key] = data
		f.componentObjects[key] = strictSharingFakeComponentICal(body)
		w.WriteHeader(status)
		return true
	}
	if sharedChange && f.fault == "attendee-organizer-mutation" {
		shared = strictSharingFakeSetProperty(shared, "ORGANIZER", "mailto:bob@example.test")
	}
	if sharedChange && f.fault == "attendee-other-mutation" {
		if updated, err := strictForceSendSetParameter(shared, "ATTENDEE", "mailto:other@example.test", "PARTSTAT", "DECLINED"); err == nil {
			shared = updated
		}
	}
	if sharedChange && f.fault == "attendee-time-mutation" {
		shared = strictSharingFakeSetProperty(shared, "DTSTART", "20260203T090000Z")
	}
	if sharedChange && f.fault == "attendee-extra-mutation" {
		if updated, err := strictSharingAttendeeInsertProperty(shared, []string{strictSharingAttendeeLine("mailto:extra@example.test", "Extra", "ACCEPTED")}); err == nil {
			shared = updated
		}
	}
	if sharedChange && f.fault == "attendee-agent-mutation" {
		if updated, err := strictAllowedChangeRemoveParameter(shared, "ATTENDEE", "mailto:bob@example.test", "SCHEDULE-AGENT"); err == nil {
			shared = updated
		}
	}
	store()
	if f.fault == "isolation-put-overwrites-creator" {
		ownerKey := key
		ownerKey.user = "alice"
		f.perUserObjects[ownerKey] = data
		f.componentObjects[ownerKey] = strictSharingFakeComponentICal(body)
	}
	if changed {
		operation := "updated"
		if !exists {
			operation = "created"
		}
		f.addResourceChangeBodies(user, calendar, objectPath, operation, base, shared)
	}
	w.WriteHeader(status)
	return true
}

func (f *strictSharingNotificationFake) serveObjectReport(w http.ResponseWriter, r *http.Request, user, path string, body []byte) bool {
	if r.Method != "REPORT" || !f.calendars[path] && !f.mounts[path] {
		return false
	}
	f.reportRequests++
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	hrefs := strictXMLChildren(root, davNamespace, "href")
	if len(hrefs) == 0 {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	var response strings.Builder
	response.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, href := range hrefs {
		requestPath := strings.TrimSpace(strictXMLText(href))
		_, objectPath, ok := f.objectLocation(user, requestPath)
		base, exists := f.objects[objectPath]
		if !ok || !exists {
			w.WriteHeader(http.StatusNotFound)
			return true
		}
		renderUser := user
		if f.fault == "isolation-report-leak" && user == "bob" {
			renderUser = "alice"
		}
		document := f.renderObject(renderUser, objectPath, base)
		if f.fault == "isolation-report-drop-override" && user == "bob" {
			document = strictSharingFakeDropOverride(document)
		}
		response.WriteString(`<D:response><D:href>` + xmlEsc(requestPath) + `</D:href><D:propstat><D:prop><C:calendar-data>` + xmlEsc(string(document)) + `</C:calendar-data></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`)
	}
	response.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(response.String()))
	return true
}

func (f *strictSharingNotificationFake) serveSchedulingMembers(w http.ResponseWriter, path string) {
	property := f.ownerCalendarProperty(path, `<D:resourcetype/>`)
	prefix := strings.TrimSuffix(path, "/") + "/"
	objects := map[string]string{}
	if f.mounts[path] {
		property = f.mountProperty(path)
		ownerPrefix := strings.TrimSuffix(f.mountOwners[path], "/") + "/"
		for object := range f.objects {
			if strings.HasPrefix(object, ownerPrefix) && !strings.Contains(strings.TrimPrefix(object, ownerPrefix), "/") {
				objects[prefix+strings.TrimPrefix(object, ownerPrefix)] = object
			}
		}
	} else {
		for object := range f.objects {
			if strings.HasPrefix(object, prefix) && !strings.Contains(strings.TrimPrefix(object, prefix), "/") {
				objects[object] = object
			}
		}
	}
	hrefs := make([]string, 0, len(objects))
	for href := range objects {
		hrefs = append(hrefs, href)
	}
	sort.Strings(hrefs)
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CS="` + csNS + `">`)
	_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(path), property)
	for _, href := range hrefs {
		_, _ = fmt.Fprintf(&body, `<D:response><D:href>%s</D:href><D:propstat><D:prop><D:resourcetype/></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`, xmlEsc(href))
	}
	body.WriteString(`</D:multistatus>`)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func (f *strictSharingNotificationFake) deleteCalendarObjects(path, user string) {
	if _, objectPath, ok := f.objectLocation(user, path); ok && objectPath != path {
		delete(f.objects, objectPath)
		for key := range f.perUserObjects {
			if key.path == objectPath {
				delete(f.perUserObjects, key)
			}
		}
		for key := range f.componentObjects {
			if key.path == objectPath {
				delete(f.componentObjects, key)
			}
		}
	}
	if f.mounts[path] {
		prefix := strings.TrimSuffix(f.mountOwners[path], "/") + "/"
		for key := range f.perUserObjects {
			if key.user == user && strings.HasPrefix(key.path, prefix) {
				delete(f.perUserObjects, key)
			}
		}
		for key := range f.componentObjects {
			if key.user == user && strings.HasPrefix(key.path, prefix) {
				delete(f.componentObjects, key)
			}
		}
	}
	if f.calendars[path] {
		prefix := strings.TrimSuffix(path, "/") + "/"
		for object := range f.objects {
			if strings.HasPrefix(object, prefix) {
				delete(f.objects, object)
			}
		}
		for key := range f.perUserObjects {
			if strings.HasPrefix(key.path, prefix) {
				delete(f.perUserObjects, key)
			}
		}
		for key := range f.componentObjects {
			if strings.HasPrefix(key.path, prefix) {
				delete(f.componentObjects, key)
			}
		}
	}
	delete(f.objects, path)
	for key := range f.perUserObjects {
		if key.path == path {
			delete(f.perUserObjects, key)
		}
	}
	for key := range f.componentObjects {
		if key.path == path {
			delete(f.componentObjects, key)
		}
	}
}

func strictSharingFakeInbox(user, path string) bool {
	return path == "/inbox/"+user || path == "/inbox/"+user+"/"
}

func (f *strictSharingNotificationFake) serveInboxPropfind(w http.ResponseWriter, user, path string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	if f.fault == "scheduling-default-unsupported" {
		_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop/><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path))
		return
	}
	state := f.defaultCalendars["/inbox/"+user+"/"]
	property := `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
	status := "HTTP/1.1 404 Not Found"
	if state.present {
		property = `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + xmlEsc(state.href) + `</D:href></C:schedule-default-calendar-URL>`
		status = "HTTP/1.1 200 OK"
	}
	_, _ = fmt.Fprintf(w, `<D:multistatus xmlns:D="DAV:"><D:response><D:href>%s</D:href><D:propstat><D:prop>%s</D:prop><D:status>%s</D:status></D:propstat></D:response></D:multistatus>`, xmlEsc(path), property, status)
}

func (f *strictSharingNotificationFake) serveInboxPatch(w http.ResponseWriter, user, path string, body []byte) {
	f.patchRequests++
	local, set, href := strictSharingFakePatchRequest(body)
	if local != strictDefaultCalendarProperty || set && href == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	target := href
	if parsed, err := url.Parse(href); err == nil && parsed.IsAbs() {
		target = parsed.EscapedPath()
	}
	shared := set && f.mounts[target]
	owned := set && f.calendars[target] && f.calendarOwners[target] == user
	if shared && (f.fault == "scheduling-high-level" || f.fault == "scheduling-default-high-level") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	code := 200
	mutate := !shared || f.fault == "scheduling-default-accepted" || f.fault == "scheduling-default-mutation"
	if shared && f.fault != "scheduling-default-accepted" {
		code = 403
	}
	if owned && f.fault == "scheduling-default-control-refused" {
		code = 403
		mutate = false
	}
	if !set {
		mutate = true
	}
	if !shared && !owned && set {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if mutate {
		key := "/inbox/" + user + "/"
		if set {
			f.defaultCalendars[key] = strictSharingFakeDefaultCalendar{present: true, href: href}
		} else {
			f.defaultCalendars[key] = strictSharingFakeDefaultCalendar{}
		}
	}
	property := `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`
	if set {
		property = `<C:schedule-default-calendar-URL xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + xmlEsc(href) + `</D:href></C:schedule-default-calendar-URL>`
	}
	strictSharingFakePatch(w, path, property, code)
}

func (f *strictSharingNotificationFake) readonlyObjectDelete(user, path string) bool {
	calendar, objectPath, ok := f.objectLocation(user, path)
	if !ok {
		return false
	}
	if _, exists := f.objects[objectPath]; !exists {
		return false
	}
	owner := f.calendarOwners[calendar]
	if owner == "" {
		owner = "alice"
	}
	if user == owner {
		return false
	}
	invite := f.invites[calendar]
	return invite != nil && invite.access == "read"
}

func (f *strictSharingNotificationFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user := strictSharingFakeUser(r)
	path := r.URL.Path
	body, _ := io.ReadAll(r.Body)
	if strictSharingFakeInbox(user, path) && (r.Method == "PROPFIND" || r.Method == "PROPPATCH") {
		if r.Method == "PROPFIND" {
			f.serveInboxPropfind(w, user, path)
		} else {
			f.serveInboxPatch(w, user, path, body)
		}
		return
	}
	if f.servePerUserProperty(w, r, user, path, body) {
		return
	}
	if f.serveObjectReport(w, r, user, path, body) {
		return
	}
	if r.Method == "COPY" || r.Method == "MOVE" {
		f.serveTransfer(w, r, user, path)
		return
	}
	if r.Method == "PROPFIND" && strings.Contains(string(body), "sharing-transfer-probe") {
		f.serveDeadControlPropfind(w, path)
		return
	}
	if r.Method == "PROPPATCH" {
		if value, ok := strictSharingFakeDeadControl(body); ok {
			f.patchRequests++
			_, principalCopy := f.principalCopies[path]
			property := `<X:sharing-transfer-probe xmlns:X="` + testNamespace + `">` + xmlEsc(value) + `</X:sharing-transfer-probe>`
			code := 200
			if f.fault == "dead-control-refused" || f.fault == "principal-dead-control-refused" && principalCopy {
				property = `<X:sharing-transfer-probe xmlns:X="` + testNamespace + `"/>`
				code = 403
			} else {
				f.deadControls[path] = value
			}
			strictSharingFakePatch(w, path, property, code)
			return
		}
	}
	if r.Method == "PROPFIND" || r.Method == "PROPPATCH" {
		if _, ok := f.principalCopies[path]; ok {
			if r.Method == "PROPFIND" {
				f.servePrincipal(w, r, user, body)
			} else {
				f.servePatchPrincipal(w, path, user, body)
			}
			return
		}
	}
	if r.Method == "PROPFIND" && (path == "/" || path == "/principals/"+user || path == "/principals/"+user+"/") {
		f.servePrincipal(w, r, user, body)
		return
	}
	if r.Method == "PROPPATCH" && (path == "/principals/"+user || path == "/principals/"+user+"/") {
		f.servePatchPrincipal(w, path, user, body)
		return
	}
	if r.Method == "PROPPATCH" && f.calendars[path] || r.Method == "PROPPATCH" && f.mounts[path] {
		f.servePatchCalendarResource(w, path, body)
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
		f.servePatchNotification(w, path, body)
		return
	}
	if r.Method == "MKCALENDAR" {
		if f.fault == "fixture-refused" || f.fault == "scheduling-destination-refused" && user == "bob" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendars[path] = true
		f.calendarOwners[path] = user
		f.attendeeUpdated = false
		f.created++
		w.WriteHeader(http.StatusCreated)
		return
	}
	if r.Method == "PROPFIND" && user == "bob" && (path == "/calendars/bob" || path == "/calendars/bob/") {
		f.serveHome(w)
		return
	}
	if r.Method == "PROPFIND" && r.Header.Get("Depth") == "1" && (strings.Contains(path, "strict-sharing-scheduling") || strings.Contains(path, "strict-sharing-readonly")) && (f.mounts[path] || f.calendars[path]) {
		f.serveSchedulingMembers(w, path)
		return
	}
	if r.Method == "PROPFIND" && f.mounts[path] {
		f.serveMountPropfind(w, path, body)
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
	if r.Method == "PUT" && f.serveObjectPut(w, user, path, body) {
		return
	}
	if f.fault == "cleanup-get-405" && r.Method == "PROPFIND" && strings.HasPrefix(path, "/calendars/alice/") && !f.calendars[path] {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method == "GET" && f.serveObjectGet(w, user, path) {
		return
	}
	if r.Method == "GET" {
		if f.fault == "principal-preflight-refused" && strings.Contains(path, "-principal-copy") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if _, ok := f.principalCopies[path]; ok {
			w.WriteHeader(http.StatusOK)
			return
		}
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
		if f.fault == "cleanup-get-405" && strings.HasPrefix(path, "/calendars/alice/") {
			w.WriteHeader(http.StatusMethodNotAllowed)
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
		deleteTarget := strings.HasSuffix(path, "/delete.ics")
		if deleteTarget && f.fault == "data-delete-refused" && !f.dataDeleteRefused {
			f.dataDeleteRefused = true
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if deleteTarget && f.fault == "data-delete-source-remains" && !f.dataDeleteIgnored {
			f.dataDeleteIgnored = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
		readonlyDelete := f.readonlyObjectDelete(user, path)
		if readonlyDelete && f.fault != "readonly-delete-accepted" && f.fault != "readonly-delete-mutation" {
			status := http.StatusForbidden
			if f.fault == "readonly-high-level" {
				status = http.StatusMethodNotAllowed
			}
			w.WriteHeader(status)
			return
		}
		deleteCalendar := ""
		deleteObject := ""
		deleteObjectOK := false
		if calendar, objectPath, ok := f.objectLocation(user, path); ok && !f.calendars[path] && !f.mounts[path] {
			if _, exists := f.objects[objectPath]; exists {
				deleteCalendar = calendar
				deleteObject = objectPath
				deleteObjectOK = true
			}
		}
		f.deletePerUserProperties(path, user)
		f.deleteCalendarObjects(path, user)
		if deleteObjectOK {
			f.addResourceChange(user, deleteCalendar, deleteObject, "deleted")
		}
		if deleteTarget && f.fault == "data-delete-unrelated" {
			keep := strings.TrimSuffix(path, "delete.ics") + "keep.ics"
			f.deletePerUserProperties(keep, user)
			f.deleteCalendarObjects(keep, user)
		}
		if strings.HasPrefix(path, "/calendars/alice/") && f.calendars[path] {
			for key := range f.notifyChangeCounts {
				if strings.HasSuffix(key, "|"+path) {
					delete(f.notifyChangeCounts, key)
				}
			}
			if invite := f.invites[path]; invite != nil && f.fault != "missing-notification" {
				f.addNotification("bob", "invite-notification", "invite-deleted", invite.uid, path, "")
			}
			delete(f.invites, path)
		}
		delete(f.calendars, path)
		delete(f.calendarOwners, path)
		delete(f.collections, path)
		delete(f.sharedOwners, path)
		delete(f.mounts, path)
		delete(f.mountOwners, path)
		delete(f.notifications, path)
		delete(f.principalCopies, path)
		delete(f.deadControls, path)
		for key := range f.propertyOverrides {
			if strings.HasPrefix(key, path+"|") {
				delete(f.propertyOverrides, key)
			}
		}
		for key := range f.deadProperties {
			if strings.HasPrefix(key, path+"|") {
				delete(f.deadProperties, key)
			}
		}
		if readonlyDelete && f.fault == "readonly-delete-mutation" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}
