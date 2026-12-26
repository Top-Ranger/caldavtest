package groups

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
)

type strictResourceSharingEnforcementCounters struct {
	total       int
	options     int
	mkcalendars int
	puts        int
	gets        int
	propfinds   int
	acls        int
	posts       int
	deletes     int
	proppatches int
	copies      int
	moves       int
}

type strictResourceSharingEnforcementNotification struct {
	body        string
	property    string
	contentType string
}

type strictResourceSharingEnforcementSnapshot struct {
	counters      strictResourceSharingEnforcementCounters
	calendars     int
	objects       int
	mounts        int
	notifications int
	invites       int
	baseline      bool
}

type strictResourceSharingEnforcementFake struct {
	mu                    sync.Mutex
	fault                 string
	token                 bool
	calendarHome          bool
	aclFeature            bool
	secondUser            bool
	thirdUser             bool
	client2               bool
	client3               bool
	currentPrincipal      bool
	secondPrincipal       bool
	thirdPrincipal        bool
	secondHome            bool
	thirdHome             bool
	notifications         bool
	calendars             map[string]string
	objects               map[string][]byte
	acls                  map[string]*strictXMLNode
	invites               map[string]string
	shareAccess           map[string]string
	shareResourceURI      map[string]string
	notificationsByUser   map[string]map[string]strictResourceSharingEnforcementNotification
	granted               map[string]bool
	originalACLs          map[string]string
	originalNotifications map[string]string
	fixtureToken          string
	postSeen              bool
	actorMutated          bool
	mutationStage         int
	mutationStatuses      map[string]map[string]string
	mutationAccess        map[string]map[string]string
	mutationOrder         map[string][]string
	instantStage          int
	instantMount          string
	instantOwnerCalendar  string
	instantWriteSeen      bool
	invalidSeen           map[string]bool
	invalidContentTypes   map[string]string
	invalidPresent        map[string]bool
	inviteStage           int
	inviteReads           map[string]int
	inviteStatuses        map[string]string
	inviteAccess          map[string]string
	inviteNotifications   map[string][]string
	acceptStage           int
	acceptCurrentCalendar string
	acceptProfile         string
	acceptHost            string
	acceptStatuses        map[string]string
	acceptAccess          map[string]string
	acceptInviteHrefs     map[string]string
	acceptMounts          map[string]string
	acceptOwnerReplyHrefs map[string]string
	acceptShareURIReads   map[string]int
	acceptRequests        []strictResourceSharingAcceptRequest
	acceptInvalidRequests []strictResourceSharingAcceptInvalidRequest
	declineRequests       []strictResourceSharingDeclineRequest
	declineDeleteSeen     map[string]bool
	access                *strictResourceSharingAccessFakeState
	role                  *strictResourceSharingRoleFakeState
	transfer              *strictResourceSharingTransferFakeState
	protection            *strictResourceSharingProtectionFakeState
	deletion              *strictResourceSharingDeletionFakeState
	revocation            *strictResourceSharingRevocationFakeState
	counters              strictResourceSharingEnforcementCounters
}

func strictResourceSharingEnforcementACL(user string) *strictXMLNode {
	acl, err := strictParseXML([]byte(`<D:acl xmlns:D="DAV:"><D:ace><D:principal><D:href>/principals/` + user + `/</D:href></D:principal><D:grant><D:privilege><D:all/></D:privilege></D:grant></D:ace></D:acl>`))
	if err != nil {
		panic(err)
	}
	return acl
}

func strictResourceSharingEnforcementExistingNotification(user string) strictResourceSharingEnforcementNotification {
	return strictResourceSharingEnforcementNotification{
		body:     `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-01-01T00:00:00Z</D:dtstamp><D:comment>Existing ` + user + `</D:comment></D:notification>`,
		property: `<CS:notificationtype xmlns:CS="` + csNS + `"><CS:systemstatus type="low"/></CS:notificationtype>`,
	}
}

func newStrictResourceSharingEnforcementFake(fault string) *strictResourceSharingEnforcementFake {
	fake := &strictResourceSharingEnforcementFake{
		fault: fault, token: true, calendarHome: true, aclFeature: true, secondUser: true, thirdUser: true, client2: true, client3: true,
		currentPrincipal: true, secondPrincipal: true, thirdPrincipal: true, secondHome: true, thirdHome: true, notifications: true,
		calendars: map[string]string{"/calendars/alice/original": "alice", "/calendars/bob/original": "bob", "/calendars/charlie/original": "charlie"},
		objects: map[string][]byte{
			"/calendars/alice/original/keep.ics":   []byte("alice-baseline"),
			"/calendars/bob/original/keep.ics":     []byte("bob-baseline"),
			"/calendars/charlie/original/keep.ics": []byte("charlie-baseline"),
		},
		acls: map[string]*strictXMLNode{}, invites: map[string]string{}, shareAccess: map[string]string{}, shareResourceURI: map[string]string{},
		notificationsByUser: map[string]map[string]strictResourceSharingEnforcementNotification{}, granted: map[string]bool{},
		originalACLs: map[string]string{}, originalNotifications: map[string]string{},
		invalidSeen: map[string]bool{}, invalidContentTypes: map[string]string{}, invalidPresent: map[string]bool{},
		inviteReads: map[string]int{}, inviteStatuses: map[string]string{}, inviteAccess: map[string]string{}, inviteNotifications: map[string][]string{},
		acceptStatuses: map[string]string{}, acceptAccess: map[string]string{}, acceptInviteHrefs: map[string]string{}, acceptMounts: map[string]string{},
		acceptOwnerReplyHrefs: map[string]string{}, acceptShareURIReads: map[string]int{},
	}
	for path, owner := range fake.calendars {
		fake.acls[path] = strictResourceSharingEnforcementACL(owner)
		rendered, _ := strictPrivateEventsPublicRenderXML(fake.acls[path])
		fake.originalACLs[path] = rendered
	}
	for _, user := range []string{"alice", "bob", "charlie"} {
		collection := "/notifications/" + user
		path := collection + "/existing.xml"
		notification := strictResourceSharingEnforcementExistingNotification(user)
		fake.notificationsByUser[collection] = map[string]strictResourceSharingEnforcementNotification{path: notification}
		fake.originalNotifications[path] = notification.body + "\x00" + notification.property
	}
	return fake
}

func strictResourceSharingEnforcementPath(path string) string {
	if path == "/" {
		return ""
	}
	return strings.TrimSuffix(path, "/")
}

func strictResourceSharingEnforcementUserPath(user string) string {
	return "/principals/" + user + "/"
}

func strictResourceSharingEnforcementHome(user string) string {
	return "/calendars/" + user
}

func strictResourceSharingEnforcementNotifications(user string) string {
	return "/notifications/" + user
}

func strictResourceSharingEnforcementPropstat(w http.ResponseWriter, code int, property string) {
	_, _ = fmt.Fprintf(w, `<D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 %d Status</D:status></D:propstat>`, property, code)
}

func strictResourceSharingEnforcementStart(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:CS="`+csNS+`">`)
}

func strictResourceSharingEnforcementResponseStart(w http.ResponseWriter, path string) {
	_, _ = fmt.Fprintf(w, `<D:response><D:href>%s</D:href>`, xmlEsc(path))
}

func (f *strictResourceSharingEnforcementFake) servePrincipal(w http.ResponseWriter, path, user string, body []byte) {
	text := string(body)
	strictResourceSharingEnforcementStart(w)
	if path == "" {
		strictResourceSharingEnforcementResponseStart(w, "/")
		property := `<D:current-user-principal xmlns:D="DAV:"><D:href>` + strictResourceSharingEnforcementUserPath(user) + `</D:href></D:current-user-principal>`
		if user == "bob" && !f.secondPrincipal || user == "charlie" && !f.thirdPrincipal {
			property = `<D:current-user-principal xmlns:D="DAV:"/>`
		}
		strictResourceSharingEnforcementPropstat(w, http.StatusOK, property)
		_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
		return
	}
	strictResourceSharingEnforcementResponseStart(w, path)
	if strings.Contains(text, "calendar-home-set") {
		property := `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"><D:href>` + strictResourceSharingEnforcementHome(user) + `</D:href></C:calendar-home-set>`
		if user == "bob" && !f.secondHome || user == "charlie" && !f.thirdHome {
			property = `<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav" xmlns:D="DAV:"/>`
		}
		strictResourceSharingEnforcementPropstat(w, http.StatusOK, property)
	}
	if strings.Contains(text, "notification-URL") {
		advertised := f.notifications && !(user == "alice" && (f.fault == "invite-owner-notifications-missing" || f.fault == "accept-owner-notifications-missing" || f.fault == "access-owner-notifications-missing"))
		if advertised {
			property := `<CS:notification-URL xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:href>` + strictResourceSharingEnforcementNotifications(user) + `</D:href></CS:notification-URL>`
			strictResourceSharingEnforcementPropstat(w, http.StatusOK, property)
		} else {
			strictResourceSharingEnforcementPropstat(w, http.StatusNotFound, `<CS:notification-URL xmlns:CS="`+csNS+`"/>`)
		}
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func (f *strictResourceSharingEnforcementFake) supportedProperty(path string) string {
	if f.fault == "supported-missing" && (strings.Contains(path, "strict-resource-sharing-enforcement") || strictResourceSharingMutationPath(path) || strictResourceSharingInstantPath(path) || strictResourceSharingInvalidPath(path) || strictResourceSharingInvitePath(path) || strictResourceSharingAcceptPath(path) || strictResourceSharingAccessPath(path)) {
		return `<D:supported-privilege-set xmlns:D="DAV:"><D:supported-privilege><D:privilege><D:all/></D:privilege></D:supported-privilege></D:supported-privilege-set>`
	}
	markers := ""
	if f.fault == "abstract-protected" {
		markers = `<D:abstract/><D:protected/>`
	}
	return `<D:supported-privilege-set xmlns:D="DAV:"><D:supported-privilege><D:privilege><D:all/></D:privilege><D:description xml:lang="en">All</D:description><D:supported-privilege><D:privilege><D:share/></D:privilege>` + markers + `<D:description xml:lang="en">Share</D:description></D:supported-privilege></D:supported-privilege></D:supported-privilege-set>`
}

func (f *strictResourceSharingEnforcementFake) currentProperty(user, path string) string {
	privileges := `<D:privilege><D:read/></D:privilege>`
	owner := f.calendars[path]
	if owner == user {
		privileges = `<D:privilege><D:all/></D:privilege><D:privilege><D:share/></D:privilege>`
		if f.fault == "owner-share-missing" && (strings.Contains(path, "strict-resource-sharing-enforcement") || strictResourceSharingMutationPath(path) || strictResourceSharingInstantPath(path) || strictResourceSharingInvalidPath(path) || strictResourceSharingInvitePath(path) || strictResourceSharingAcceptPath(path) || strictResourceSharingAccessPath(path)) {
			privileges = `<D:privilege><D:all/></D:privilege>`
		}
	} else if user == "bob" && f.granted[path] {
		privileges = `<D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege><D:privilege><D:read-acl/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>`
		if f.fault == "actor-share-present" || f.actorMutated {
			privileges += `<D:privilege><D:share/></D:privilege>`
		}
		if f.fault == "actor-write-missing" {
			privileges = `<D:privilege><D:read/></D:privilege><D:privilege><D:read-acl/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>`
		}
	}
	return `<D:current-user-privilege-set xmlns:D="DAV:">` + privileges + `</D:current-user-privilege-set>`
}

func (f *strictResourceSharingEnforcementFake) inviteProperty(path string) (string, int) {
	if strictResourceSharingAcceptPath(path) {
		return f.acceptInviteProperty(path)
	}
	if strictResourceSharingInvitePath(path) {
		return f.inviteNotificationInviteProperty(path)
	}
	if strictResourceSharingInvalidPath(path) {
		return f.invalidInviteProperty(path)
	}
	if strictResourceSharingInstantPath(path) {
		return f.instantInviteProperty(path)
	}
	if strictResourceSharingMutationPath(path) {
		return f.mutationInviteProperty(path)
	}
	if invite := f.invites[path]; invite != "" {
		return invite, http.StatusOK
	}
	if f.fault == "initial-invite-nonempty" && strings.Contains(path, "strict-resource-sharing-enforcement") {
		return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`, http.StatusOK
	}
	if f.fault == "invite-omitted" {
		return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) accessProperty(path string) (string, int) {
	if strictResourceSharingAcceptPath(path) {
		return f.acceptAccessProperty(path)
	}
	if strictResourceSharingInvitePath(path) {
		return f.inviteNotificationAccessProperty(path)
	}
	if strictResourceSharingInvalidPath(path) {
		return f.invalidAccessProperty(path)
	}
	if strictResourceSharingInstantPath(path) {
		return f.instantAccessProperty(path)
	}
	if strictResourceSharingMutationPath(path) {
		return f.mutationAccessProperty(path)
	}
	if access := f.shareAccess[path]; access != "" {
		return access, http.StatusOK
	}
	if strings.Contains(path, "strict-resource-sharing-enforcement") {
		switch f.fault {
		case "explicit-not-shared":
			return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK
		case "initial-access-shared-owner":
			return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
		}
	}
	return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound
}

func (f *strictResourceSharingEnforcementFake) resourceProperty(user, path, local string) (string, int) {
	if f.revocation != nil {
		if property, code, ok := f.revocation.resourceProperty(f, path, local); ok {
			return property, code
		}
	}
	if f.deletion != nil {
		if property, code, ok := f.deletion.resourceProperty(f, path, local); ok {
			return property, code
		}
	}
	if f.protection != nil {
		if property, code, ok := f.protection.resourceProperty(f, path, local); ok {
			return property, code
		}
	}
	if f.transfer != nil {
		if property, code, ok := f.transfer.resourceProperty(f, path, local); ok {
			return property, code
		}
	}
	if f.role != nil {
		if property, code, ok := f.role.resourceProperty(f, user, path, local); ok {
			return property, code
		}
	}
	if f.access != nil {
		if property, code, ok := f.access.resourceProperty(f, path, local); ok {
			return property, code
		}
	}
	_, calendar := f.calendars[path]
	_, object := f.objects[path]
	switch local {
	case "resourcetype":
		if calendar {
			if f.fault == "accept-mount-not-calendar" && path == f.acceptMounts[f.acceptCurrentCalendar] {
				return `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`, http.StatusOK
			}
			if f.fault == "instant-mount-not-calendar" && path == f.instantMount {
				return `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`, http.StatusOK
			}
			return `<D:resourcetype xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:collection/><C:calendar/></D:resourcetype>`, http.StatusOK
		}
		if object {
			return `<D:resourcetype xmlns:D="DAV:"/>`, http.StatusOK
		}
		if strings.HasPrefix(path, "/notifications/") && !strings.HasSuffix(path, ".xml") {
			return `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`, http.StatusOK
		}
	case "displayname":
		if calendar || object {
			return `<D:displayname xmlns:D="DAV:">` + xmlEsc(path) + `</D:displayname>`, http.StatusOK
		}
	case "owner":
		if owner := f.calendars[path]; owner != "" {
			return `<D:owner xmlns:D="DAV:"><D:href>` + strictResourceSharingEnforcementUserPath(owner) + `</D:href></D:owner>`, http.StatusOK
		}
	case "acl":
		if acl := f.acls[path]; acl != nil {
			if f.fault == "acl-readback-mismatch" && len(acl.Children) > 1 {
				copyACL := *acl
				copyACL.Children = append([]*strictXMLNode(nil), acl.Children[:len(acl.Children)-1]...)
				acl = &copyACL
			}
			rendered, _ := strictPrivateEventsPublicRenderXML(acl)
			return rendered, http.StatusOK
		}
	case "supported-privilege-set":
		if calendar {
			return f.supportedProperty(path), http.StatusOK
		}
	case "current-user-privilege-set":
		if calendar {
			return f.currentProperty(user, path), http.StatusOK
		}
	case "share-access":
		return f.accessProperty(path)
	case "invite":
		return f.inviteProperty(path)
	case "share-resource-uri":
		if strictResourceSharingAcceptPath(path) || f.acceptMounts[f.acceptCurrentCalendar] == path {
			return f.acceptShareURIProperty(path)
		}
		if property := f.shareResourceURI[path]; property != "" {
			return property, http.StatusOK
		}
	}
	property := `<D:` + local + ` xmlns:D="DAV:"/>`
	if local == "supported-privilege-set" || local == "current-user-privilege-set" {
		property = `<D:` + local + ` xmlns:D="DAV:"/>`
	}
	return property, http.StatusNotFound
}

func (f *strictResourceSharingEnforcementFake) serveResourcePropfind(w http.ResponseWriter, path, user string, body []byte) {
	if f.protection != nil && f.protection.serveAllprop(w, f, path, body) {
		return
	}
	strictResourceSharingEnforcementStart(w)
	strictResourceSharingEnforcementResponseStart(w, path)
	for _, local := range []string{"resourcetype", "displayname", "per-instance", "owner", "acl", "share-access", "invite", "share-resource-uri", "supported-privilege-set", "current-user-privilege-set"} {
		if !strings.Contains(string(body), local) {
			continue
		}
		property, code := f.resourceProperty(user, path, local)
		strictResourceSharingEnforcementPropstat(w, code, property)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func (f *strictResourceSharingEnforcementFake) serveHome(w http.ResponseWriter, path, user string, body []byte) {
	strictResourceSharingEnforcementStart(w)
	strictResourceSharingEnforcementResponseStart(w, path)
	for _, local := range []string{"resourcetype", "displayname", "per-instance", "owner", "acl", "share-access", "invite", "share-resource-uri"} {
		if !strings.Contains(string(body), local) {
			continue
		}
		property := `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`
		code := http.StatusOK
		switch local {
		case "resourcetype":
		case "displayname":
			property = `<D:displayname xmlns:D="DAV:">` + xmlEsc(path) + `</D:displayname>`
		case "owner":
			property = `<D:owner xmlns:D="DAV:"><D:href>` + strictResourceSharingEnforcementUserPath(user) + `</D:href></D:owner>`
		default:
			property, code = f.resourceProperty(user, path, local)
		}
		strictResourceSharingEnforcementPropstat(w, code, property)
	}
	_, _ = fmt.Fprint(w, `</D:response>`)
	members := []string{}
	for candidate := range f.calendars {
		parent := strings.TrimSuffix(strictHrefPath(path), "/")
		candidatePath := strictHrefPath(candidate)
		if strings.HasPrefix(candidatePath, parent+"/") && !strings.Contains(strings.TrimPrefix(candidatePath, parent+"/"), "/") {
			members = append(members, candidate)
		}
	}
	sort.Strings(members)
	for _, candidate := range members {
		strictResourceSharingEnforcementResponseStart(w, candidate)
		for _, local := range []string{"resourcetype", "displayname", "per-instance", "owner", "acl", "share-access", "invite", "share-resource-uri"} {
			if !strings.Contains(string(body), local) {
				continue
			}
			property, code := f.resourceProperty(user, candidate, local)
			strictResourceSharingEnforcementPropstat(w, code, property)
		}
		_, _ = fmt.Fprint(w, `</D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictResourceSharingEnforcementFake) serveNotifications(w http.ResponseWriter, collection, user string, body []byte) {
	strictResourceSharingEnforcementStart(w)
	strictResourceSharingEnforcementResponseStart(w, collection)
	if strings.Contains(string(body), "notificationtype") {
		strictResourceSharingEnforcementPropstat(w, http.StatusOK, `<CS:notificationtype xmlns:CS="`+csNS+`"/>`)
	}
	if strings.Contains(string(body), "resourcetype") {
		strictResourceSharingEnforcementPropstat(w, http.StatusOK, `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`)
	}
	_, _ = fmt.Fprint(w, `</D:response>`)
	paths := []string{}
	for path := range f.notificationsByUser[collection] {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		strictResourceSharingEnforcementResponseStart(w, path)
		if strings.Contains(string(body), "notificationtype") {
			strictResourceSharingEnforcementPropstat(w, http.StatusOK, f.notificationsByUser[collection][path].property)
		}
		if strings.Contains(string(body), "resourcetype") {
			strictResourceSharingEnforcementPropstat(w, http.StatusOK, `<D:resourcetype xmlns:D="DAV:"/>`)
		}
		_, _ = fmt.Fprint(w, `</D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
	_ = user
}

func (f *strictResourceSharingEnforcementFake) notification(collection, path string) (strictResourceSharingEnforcementNotification, bool) {
	notification, ok := f.notificationsByUser[collection][path]
	return notification, ok
}

func (f *strictResourceSharingEnforcementFake) denial(w http.ResponseWriter, r *http.Request, path string) {
	if f.fault == "denial-hidden" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	if f.fault == "denial-malformed" {
		_, _ = w.Write([]byte("not-xml"))
		return
	}
	if f.fault == "denial-missing-need" {
		_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"/>`)
		return
	}
	target := path
	if f.fault == "denial-wrong-target" {
		target = "/calendars/alice/original"
	}
	if f.fault == "denial-absolute" {
		target = "http://" + r.Host + path
	}
	privilege := "share"
	if f.fault == "denial-wrong-privilege" {
		privilege = "read"
	}
	resource := `<D:resource><D:href>` + xmlEsc(target) + `</D:href><D:privilege><D:` + privilege + `/></D:privilege></D:resource>`
	if f.fault == "denial-multiple" {
		resource = `<D:resource><D:href>/calendars/alice/original</D:href><D:privilege><D:read/></D:privilege></D:resource>` + resource
	}
	need := `<D:need-privileges>` + resource + `</D:need-privileges>`
	if f.fault == "denial-nested" {
		need = `<D:wrapper>` + need + `</D:wrapper>`
	}
	_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:">`+need+`</D:error>`)
}

func (f *strictResourceSharingEnforcementFake) applyInvite(path string) {
	f.invites[path] = `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-noresponse/><D:share-access><D:read-write/></D:share-access><D:prop><D:displayname>` + xmlEsc(f.fixtureToken) + `</D:displayname></D:prop><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment></D:sharee></D:invite>`
}

func (f *strictResourceSharingEnforcementFake) applyMount(path string) {
	mount := "/calendars/charlie/" + f.fixtureToken + "-mount"
	f.calendars[mount] = "charlie"
	f.acls[mount] = strictResourceSharingEnforcementACL("charlie")
	f.shareAccess[mount] = `<D:share-access xmlns:D="DAV:"><D:read-write/></D:share-access>`
	f.shareResourceURI[mount] = `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(path) + `</D:href></D:share-resource-uri>`
}

func (f *strictResourceSharingEnforcementFake) applyNotification(path string) {
	collection := "/notifications/charlie"
	href := collection + "/" + f.fixtureToken + ".xml"
	f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{
		body:     `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-03-03T00:00:00Z</D:dtstamp><D:share-invite-notification><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment><D:sharer-resource-uri><D:href>` + xmlEsc(path) + `</D:href></D:sharer-resource-uri></D:share-invite-notification></D:notification>`,
		property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`,
	}
}

func (f *strictResourceSharingEnforcementFake) applyACL(path string) {
	ace, err := strictParseXML([]byte(`<D:ace xmlns:D="DAV:"><D:principal><D:href>/principals/charlie/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace>`))
	if err == nil {
		f.acls[path].Children = append(f.acls[path].Children, ace)
	}
}

func (f *strictResourceSharingEnforcementFake) servePost(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	comment := strictXMLDescendant(root, davNamespace, "comment")
	f.fixtureToken = strictXMLText(comment)
	switch f.fault {
	case "mutation-invite", "accepted-mutation":
		f.applyInvite(path)
	case "mutation-acl":
		f.applyACL(path)
	case "mutation-mount":
		f.applyMount(path)
	case "mutation-notification":
		f.applyNotification(path)
	case "mutation-object":
		for candidate, content := range f.objects {
			if strings.HasPrefix(candidate, path+"/") {
				f.objects[candidate] = bytes.Replace(content, []byte("Resource sharing enforcement"), []byte("Changed by denied share"), 1)
			}
		}
	case "mutation-actor":
		f.actorMutated = true
	}
	f.postSeen = true
	if f.fault == "denial-accepted" || f.fault == "accepted-mutation" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.denial(w, r, path)
}

func (f *strictResourceSharingEnforcementFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counters.total++
	path := strictResourceSharingEnforcementPath(r.URL.Path)
	user, _, _ := r.BasicAuth()
	body, _ := io.ReadAll(r.Body)
	switch r.Method {
	case http.MethodOptions:
		f.counters.options++
		if f.token && f.fault != "collection-token-missing" {
			w.Header().Set("DAV", "1, 2, calendar-access, acl, resource-sharing")
		} else {
			w.Header().Set("DAV", "1, 2, calendar-access, acl")
		}
		w.WriteHeader(http.StatusOK)
	case "PROPFIND":
		f.counters.propfinds++
		if path == "" || path == "/principals/alice" || path == "/principals/bob" || path == "/principals/charlie" {
			f.servePrincipal(w, path, user, body)
			return
		}
		if path == "/calendars/alice" || path == "/calendars/bob" || path == "/calendars/charlie" {
			f.serveHome(w, path, user, body)
			return
		}
		if strings.HasPrefix(path, "/notifications/") {
			collection := path
			if strings.HasSuffix(path, ".xml") {
				collection = path[:strings.LastIndex(path, "/")]
			}
			if notification, ok := f.notification(collection, path); ok && strings.HasSuffix(path, ".xml") {
				strictResourceSharingEnforcementStart(w)
				strictResourceSharingEnforcementResponseStart(w, path)
				if strings.Contains(string(body), "notificationtype") {
					strictResourceSharingEnforcementPropstat(w, http.StatusOK, notification.property)
				}
				_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
				return
			}
			if f.notificationsByUser[collection] != nil && !strings.HasSuffix(path, ".xml") {
				f.serveNotifications(w, collection, user, body)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.access != nil && f.access.serveHiddenPropfind(w, path) {
			return
		}
		if f.calendars[path] == "" && f.objects[path] == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if user == "bob" && f.fault == "denial-hidden" && f.postSeen && strings.Contains(path, "strict-resource-sharing-enforcement") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		f.serveResourcePropfind(w, path, user, body)
	case "MKCALENDAR":
		f.counters.mkcalendars++
		if f.fault == "calendar-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.calendars[path] = user
		f.acls[path] = strictResourceSharingEnforcementACL(user)
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		f.counters.puts++
		if f.revocation != nil && f.revocation.servePut(w, r, f, path, user, body) {
			return
		}
		if f.role != nil && f.role.servePut(w, r, f, path, user, body) {
			return
		}
		if f.access != nil && f.access.servePut(w, r, f, path, body) {
			return
		}
		if f.serveInstantPut(w, path, user) {
			return
		}
		if f.fault == "baseline-refused" && strings.HasSuffix(path, "/baseline.ics") || f.fault == "control-refused" && strings.HasSuffix(path, "/write-control.ics") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		f.objects[path] = append([]byte(nil), body...)
		if strictResourceSharingInstantPath(path) && strings.HasSuffix(path, "/instant-write.ics") && f.fault == "instant-write-owner-baseline-change" {
			f.instantChangeOwnerBaseline(f.instantOwnerCalendar)
		}
		if strictResourceSharingInstantPath(path) && strings.HasSuffix(path, "/instant-write.ics") && f.fault == "instant-write-ok" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if strictResourceSharingInstantPath(path) && strings.HasSuffix(path, "/instant-write.ics") && f.fault == "instant-write-no-content" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusCreated)
	case "GET":
		f.counters.gets++
		if f.revocation != nil && f.revocation.serveGet(w, r, f, path, user) {
			return
		}
		if f.role != nil && f.role.serveGet(w, f, path, user) {
			return
		}
		if f.access != nil && f.access.serveGet(w, f, path) {
			return
		}
		if f.serveInvalidGet(w, path, user) {
			return
		}
		if f.serveInstantGet(w, path, user) {
			return
		}
		if strings.HasPrefix(path, "/notifications/") && strings.HasSuffix(path, ".xml") {
			collection := path[:strings.LastIndex(path, "/")]
			if notification, ok := f.notification(collection, path); ok {
				contentType := notification.contentType
				if contentType == "" {
					contentType = "application/davnotification+xml"
				}
				if contentType == "-" {
					w.Header()["Content-Type"] = nil
				} else {
					w.Header().Set("Content-Type", contentType)
				}
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(notification.body))
				return
			}
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if content, ok := f.objects[path]; ok {
			if user == "bob" && f.fault == "actor-read-denied" && strings.Contains(path, "strict-resource-sharing-enforcement") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if f.fault == "baseline-mismatch" && strings.HasSuffix(path, "/baseline.ics") {
				content = bytes.Replace(content, []byte("Resource sharing enforcement"), []byte("Changed baseline"), 1)
				content = bytes.Replace(content, []byte("Resource sharing mutation"), []byte("Changed baseline"), 1)
				content = bytes.Replace(content, []byte("Resource sharing instant"), []byte("Changed baseline"), 1)
				content = bytes.Replace(content, []byte("Resource sharing invalid "), []byte("Changed baseline "), 1)
				content = bytes.Replace(content, []byte("Resource sharing invite notifications"), []byte("Changed baseline"), 1)
				content = bytes.Replace(content, []byte("Resource sharing accept "), []byte("Changed baseline "), 1)
			}
			if f.fault == "control-mismatch" && strings.HasSuffix(path, "/write-control.ics") {
				content = bytes.Replace(content, []byte("Resource sharing write control"), []byte("Changed control"), 1)
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return
		}
		if f.calendars[path] != "" || f.notificationsByUser[path] != nil {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "PROPPATCH":
		f.counters.proppatches++
		if f.protection != nil && f.protection.serveProppatch(w, r, f, path, body) {
			return
		}
		if f.access != nil && f.access.serveProppatch(w, r, f, path, body) {
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	case "ACL":
		f.counters.acls++
		if f.role != nil && f.role.serveACL(w, r, f, path, body) {
			return
		}
		if f.fault == "acl-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		acl, err := strictParseXML(body)
		if err != nil || acl.Name.Space != davNamespace || acl.Name.Local != "acl" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.acls[path] = acl
		f.granted[path] = true
		if f.fault == "alternate-acl-status" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	case "POST":
		f.counters.posts++
		if f.revocation != nil && f.revocation.servePost(w, r, f, path, body) {
			return
		}
		if f.access != nil && f.access.servePost(w, r, f, path, body) {
			return
		}
		if f.acceptStage == 1 && strings.HasPrefix(path, "/notifications/bob/") {
			f.serveAcceptReply(w, r, path, body)
		} else if strictResourceSharingAcceptPath(path) {
			f.serveAcceptShare(w, r, path, body)
		} else if strictResourceSharingInvitePath(path) {
			f.serveInviteNotificationPost(w, path, body)
		} else if strictResourceSharingInvalidPath(path) {
			f.serveInvalidPost(w, r, path, body)
		} else if strictResourceSharingInstantPath(path) {
			f.serveInstantPost(w, path, body)
		} else if strictResourceSharingMutationPath(path) {
			f.serveMutationPost(w, path, body)
		} else {
			f.servePost(w, r, path, body)
		}
	case "DELETE":
		f.counters.deletes++
		if f.revocation != nil && f.revocation.serveDelete(w, r, f, path) {
			return
		}
		if f.deletion != nil && f.deletion.serveDelete(w, r, f, path) {
			return
		}
		if f.access != nil && f.access.serveDelete(w, f, path) {
			return
		}
		if f.serveAcceptDelete(w, r, path) {
			return
		}
		if f.serveInviteNotificationDelete(w, path) {
			return
		}
		if f.fault == "cleanup-refused" && strings.Contains(path, "caldavtest-") && f.calendars[path] != "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if f.fault == "cleanup-hidden-residual" && strings.HasSuffix(path, "/baseline.ics") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if f.objects[path] != nil {
			delete(f.objects, path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(path, "/notifications/") && strings.HasSuffix(path, ".xml") {
			collection := path[:strings.LastIndex(path, "/")]
			if f.notificationsByUser[collection] != nil {
				delete(f.notificationsByUser[collection], path)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if f.calendars[path] != "" {
			delete(f.calendars, path)
			delete(f.acls, path)
			delete(f.invites, path)
			delete(f.shareAccess, path)
			delete(f.shareResourceURI, path)
			delete(f.mutationStatuses, path)
			delete(f.mutationAccess, path)
			delete(f.mutationOrder, path)
			delete(f.invalidSeen, path)
			delete(f.inviteReads, path)
			delete(f.inviteStatuses, path)
			delete(f.inviteAccess, path)
			delete(f.inviteNotifications, path)
			delete(f.acceptStatuses, path)
			delete(f.acceptAccess, path)
			delete(f.acceptInviteHrefs, path)
			delete(f.acceptMounts, path)
			delete(f.acceptOwnerReplyHrefs, path)
			delete(f.acceptShareURIReads, path)
			prefix := path + "/"
			for candidate := range f.objects {
				if strings.HasPrefix(candidate, prefix) {
					delete(f.objects, candidate)
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	case "COPY", "MOVE":
		if r.Method == "COPY" {
			f.counters.copies++
		} else {
			f.counters.moves++
		}
		if f.transfer != nil && f.transfer.serveTransfer(w, r, f, path) {
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func strictResourceSharingEnforcementResidual(path string) bool {
	return strings.Contains(path, "caldavtest-")
}

func (f *strictResourceSharingEnforcementFake) snapshot() strictResourceSharingEnforcementSnapshot {
	snapshot := strictResourceSharingEnforcementSnapshot{counters: f.counters, baseline: true}
	for path, owner := range f.calendars {
		if strictResourceSharingEnforcementResidual(path) {
			snapshot.calendars++
			if owner == "bob" || owner == "charlie" {
				snapshot.mounts++
			}
		}
		if originalOwner, ok := map[string]string{"/calendars/alice/original": "alice", "/calendars/bob/original": "bob", "/calendars/charlie/original": "charlie"}[path]; ok && originalOwner != owner {
			snapshot.baseline = false
		}
	}
	for _, path := range []string{"/calendars/alice/original", "/calendars/bob/original", "/calendars/charlie/original"} {
		if f.calendars[path] == "" {
			snapshot.baseline = false
		}
		rendered, _ := strictPrivateEventsPublicRenderXML(f.acls[path])
		if rendered != f.originalACLs[path] {
			snapshot.baseline = false
		}
	}
	for path := range f.objects {
		if strictResourceSharingEnforcementResidual(path) {
			snapshot.objects++
		}
	}
	for path, want := range map[string]string{"/calendars/alice/original/keep.ics": "alice-baseline", "/calendars/bob/original/keep.ics": "bob-baseline", "/calendars/charlie/original/keep.ics": "charlie-baseline"} {
		if string(f.objects[path]) != want {
			snapshot.baseline = false
		}
	}
	for collection, notifications := range f.notificationsByUser {
		for path, notification := range notifications {
			if strictResourceSharingEnforcementResidual(path) {
				snapshot.notifications++
			}
			if want, ok := f.originalNotifications[path]; ok && notification.body+"\x00"+notification.property != want {
				snapshot.baseline = false
			}
		}
		_ = collection
	}
	for path := range f.originalNotifications {
		collection := path[:strings.LastIndex(path, "/")]
		if _, ok := f.notificationsByUser[collection][path]; !ok {
			snapshot.baseline = false
		}
	}
	for path, invite := range f.invites {
		if invite != "" && strictResourceSharingEnforcementResidual(path) {
			snapshot.invites++
		}
	}
	if f.access != nil {
		snapshot.objects += len(f.access.hiddenObjects)
		snapshot.calendars += len(f.access.hiddenCalendars)
	}
	return snapshot
}
