package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

type strictResourceSharingAccessRequest struct {
	method      string
	path        string
	contentType string
	body        []byte
}

type strictResourceSharingAccessCalendar struct {
	owner      string
	mount      string
	profile    string
	access     string
	token      string
	status     string
	inviteHref string
	display    map[string]string
	dead       map[string]string
}

type strictResourceSharingAccessFakeState struct {
	calendars       map[string]*strictResourceSharingAccessCalendar
	mounts          map[string]string
	current         string
	stage           int
	requests        []strictResourceSharingAccessRequest
	hiddenObjects   map[string][]byte
	hiddenCalendars map[string]bool
}

func newStrictResourceSharingAccessFake(fault string) *strictResourceSharingEnforcementFake {
	fake := newStrictResourceSharingEnforcementFake(fault)
	fake.access = &strictResourceSharingAccessFakeState{
		calendars: map[string]*strictResourceSharingAccessCalendar{}, mounts: map[string]string{},
		hiddenObjects: map[string][]byte{}, hiddenCalendars: map[string]bool{},
	}
	return fake
}

func strictResourceSharingAccessMarker(path string) string {
	if strings.Contains(path, "strict-resource-sharing-revocation-") {
		return "strict-resource-sharing-revocation-"
	}
	if strings.Contains(path, "strict-resource-sharing-deletion-") {
		return "strict-resource-sharing-deletion-"
	}
	if strings.Contains(path, "strict-resource-sharing-protection-") {
		return "strict-resource-sharing-protection-"
	}
	if strings.Contains(path, "strict-resource-sharing-transfer-") {
		return "strict-resource-sharing-transfer-"
	}
	if strings.Contains(path, "strict-resource-sharing-role-") {
		return "strict-resource-sharing-role-"
	}
	if strings.Contains(path, "strict-resource-sharing-access-") {
		return "strict-resource-sharing-access-"
	}
	return ""
}

func strictResourceSharingAccessPath(path string) bool {
	return strictResourceSharingAccessMarker(path) != ""
}

func strictResourceSharingAccessNamespace(path string) string {
	name := path[strings.LastIndex(path, "/")+1:]
	marker := strictResourceSharingAccessMarker(path)
	if index := strings.Index(name, marker); marker != "" && index > 0 {
		return strings.TrimSuffix(name[:index], "-")
	}
	return "caldavtest-access"
}

func strictResourceSharingAccessProfileName(path string) string {
	if strings.Contains(path, "strict-resource-sharing-revocation-") {
		return "read-write"
	}
	if strings.Contains(path, "strict-resource-sharing-access-read-write") || strings.Contains(path, "strict-resource-sharing-role-read-write") || strings.Contains(path, "strict-resource-sharing-transfer-read-write") || strings.Contains(path, "strict-resource-sharing-transfer-owner") || strings.Contains(path, "strict-resource-sharing-transfer-mount-write") || strings.Contains(path, "strict-resource-sharing-protection-read-write") || strings.Contains(path, "strict-resource-sharing-deletion-read-write") {
		return "read-write"
	}
	return "read-only"
}

func (f *strictResourceSharingAccessFakeState) calendarForPath(path string) *strictResourceSharingAccessCalendar {
	if calendar := f.calendars[path]; calendar != nil {
		return calendar
	}
	if owner := f.mounts[path]; owner != "" {
		return f.calendars[owner]
	}
	for owner, calendar := range f.calendars {
		if strings.HasPrefix(path, strings.TrimSuffix(owner, "/")+"/") {
			return calendar
		}
		if calendar.mount != "" && strings.HasPrefix(path, strings.TrimSuffix(calendar.mount, "/")+"/") {
			return calendar
		}
	}
	return nil
}

func (f *strictResourceSharingAccessFakeState) record(r *http.Request, path string, body []byte) {
	f.requests = append(f.requests, strictResourceSharingAccessRequest{method: r.Method, path: r.URL.RequestURI(), contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), body...)})
}

func (f *strictResourceSharingAccessFakeState) inviteProperty(calendar *strictResourceSharingAccessCalendar) string {
	return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:` + calendar.status + `/><D:share-access><D:` + calendar.access + `/></D:share-access><D:prop><D:displayname>` + xmlEsc(calendar.display[calendar.owner]) + `</D:displayname></D:prop><D:comment>` + xmlEsc(calendar.token) + `</D:comment></D:sharee></D:invite>`
}

func (f *strictResourceSharingAccessFakeState) resourceProperty(parent *strictResourceSharingEnforcementFake, path, local string) (string, int, bool) {
	if !strictResourceSharingAccessPath(path) {
		return "", 0, false
	}
	calendar := f.calendarForPath(path)
	if calendar == nil {
		switch local {
		case "invite":
			switch parent.fault {
			case "initial-invite-nonempty":
				return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`, http.StatusOK, true
			case "invite-omitted":
				return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound, true
			default:
				return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK, true
			}
		case "share-access":
			switch parent.fault {
			case "explicit-not-shared":
				return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK, true
			case "initial-access-shared-owner":
				return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK, true
			default:
				return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound, true
			}
		case "per-instance":
			return `<X:per-instance xmlns:X="` + strictResourceSharingAccessPropertyNamespace + `"/>`, http.StatusNotFound, true
		}
		return "", 0, false
	}
	if path != calendar.owner && path != calendar.mount {
		return "", 0, false
	}
	switch local {
	case "displayname":
		return `<D:displayname xmlns:D="DAV:">` + xmlEsc(calendar.display[path]) + `</D:displayname>`, http.StatusOK, true
	case "per-instance":
		value := calendar.dead[path]
		if value == "" {
			return `<X:per-instance xmlns:X="` + strictResourceSharingAccessPropertyNamespace + `"/>`, http.StatusNotFound, true
		}
		return `<X:per-instance xmlns:X="` + strictResourceSharingAccessPropertyNamespace + `">` + xmlEsc(value) + `</X:per-instance>`, http.StatusOK, true
	case "invite":
		if path == calendar.owner {
			return f.inviteProperty(calendar), http.StatusOK, true
		}
		return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK, true
	case "share-access":
		access := "shared-owner"
		if path == calendar.mount {
			access = calendar.access
		}
		return `<D:share-access xmlns:D="DAV:"><D:` + access + `/></D:share-access>`, http.StatusOK, true
	case "share-resource-uri":
		if path == calendar.mount {
			return `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(calendar.owner) + `</D:href></D:share-resource-uri>`, http.StatusOK, true
		}
		return `<D:share-resource-uri xmlns:D="DAV:"/>`, http.StatusNotFound, true
	}
	return "", 0, false
}

func (f *strictResourceSharingAccessFakeState) mountPath(owner string) string {
	marker := strictResourceSharingAccessMarker(owner)
	if marker == "" {
		marker = "strict-resource-sharing-access-"
	}
	return "/calendars/bob/" + strictResourceSharingAccessNamespace(owner) + "-" + marker + strictResourceSharingAccessProfileName(owner) + "-mount"
}

func (f *strictResourceSharingAccessFakeState) createMount(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) string {
	mount := f.mountPath(calendar.owner)
	calendar.mount = mount
	f.mounts[mount] = calendar.owner
	parent.calendars[mount] = "bob"
	parent.acls[mount] = strictResourceSharingEnforcementACL("bob")
	calendar.display[mount] = calendar.display[calendar.owner]
	for path, content := range parent.objects {
		if strings.HasPrefix(path, strings.TrimSuffix(calendar.owner, "/")+"/") {
			parent.objects[mount+strings.TrimPrefix(path, calendar.owner)] = append([]byte(nil), content...)
		}
	}
	if parent.revocation != nil {
		parent.revocation.afterMount(parent, calendar)
	}
	return mount
}

func (f *strictResourceSharingAccessFakeState) replyTarget(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) string {
	if parent.fault == "access-reply-cross-origin" {
		return "http://example.test/reply"
	}
	if parent.fault == "access-reply-absolute" {
		return calendar.inviteHref
	}
	return "?invite-reply"
}

func (f *strictResourceSharingAccessFakeState) createInvitation(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) {
	collection := strictResourceSharingEnforcementNotifications("bob")
	marker := strictResourceSharingAccessMarker(calendar.owner)
	if marker == "" {
		marker = "strict-resource-sharing-access-"
	}
	href := fmt.Sprintf("%s/%s-%s%s-invite.xml", collection, strictResourceSharingAccessNamespace(calendar.owner), marker, calendar.profile)
	calendar.inviteHref = href
	reply := ""
	if parent.fault != "access-invite-missing-reply" {
		reply = `<D:reply-url><D:href>` + xmlEsc(f.replyTarget(parent, calendar)) + `</D:href></D:reply-url>`
	}
	resource := calendar.owner
	if parent.transfer != nil {
		resource = parent.transfer.invitationURI(parent, calendar)
	}
	body := `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-09-09T00:00:00Z</D:dtstamp><D:share-invite-notification><D:principal><D:href>/principals/alice/</D:href></D:principal><D:` + calendar.status + `/><D:sharer-resource-uri><D:href>` + xmlEsc(resource) + `</D:href></D:sharer-resource-uri><D:share-access><D:` + calendar.access + `/></D:share-access><D:prop><D:resourcetype><D:collection/><C:calendar xmlns:C="urn:ietf:params:xml:ns:caldav"/></D:resourcetype><D:displayname>` + xmlEsc(calendar.display[calendar.owner]) + `</D:displayname></D:prop>` + reply + `<D:comment>` + xmlEsc(calendar.token) + `</D:comment></D:share-invite-notification></D:notification>`
	parent.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: body, property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`}
}

func (f *strictResourceSharingAccessFakeState) serveShare(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	profile := strictResourceSharingAccessProfileName(path)
	access := "read"
	if profile == "read-write" {
		access = "read-write"
	}
	inputs := strictResourceSharingMutationInputs(root)
	if len(inputs) != 1 || inputs[0].href != strictResourceSharingEnforcementUserPath("bob") || inputs[0].access != access {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	f.record(r, path, body)
	token := strictXMLText(strictXMLDescendant(root, davNamespace, "comment"))
	calendar := &strictResourceSharingAccessCalendar{
		owner: path, profile: profile, access: access, token: token, status: "invite-noresponse",
		display: map[string]string{path: token + "-displayname"}, dead: map[string]string{},
	}
	if parent.fault == "access-instant" {
		calendar.status = "invite-accepted"
	}
	if parent.fault == "access-wrong-access" {
		calendar.access = "read"
		if access == "read" {
			calendar.access = "read-write"
		}
	}
	f.calendars[path] = calendar
	f.current = path
	f.stage = 1
	if parent.fault == "access-preaccept-mount" {
		f.createMount(parent, calendar)
	}
	if calendar.status == "invite-accepted" {
		f.createMount(parent, calendar)
		f.stage = 2
	} else if parent.notifications {
		f.createInvitation(parent, calendar)
	}
	w.WriteHeader(http.StatusNoContent)
	return true
}

func (f *strictResourceSharingAccessFakeState) serveAccept(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	calendar := f.calendars[f.current]
	if calendar == nil || path != calendar.inviteHref {
		return false
	}
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "invite-reply" || strictXMLFirst(root, davNamespace, "invite-accepted") == nil {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	createIn := strictXMLFirst(root, davNamespace, "create-in")
	if createIn == nil || len(strictXMLChildren(createIn, davNamespace, "href")) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	f.record(r, path, body)
	if parent.fault == "access-accept-status-500" {
		w.WriteHeader(http.StatusInternalServerError)
		return true
	}
	if parent.fault != "access-mount-missing" {
		f.createMount(parent, calendar)
	}
	calendar.status = "invite-accepted"
	f.stage = 2
	if parent.fault != "access-invite-retained" {
		delete(parent.notificationsByUser[strictResourceSharingEnforcementNotifications("bob")], calendar.inviteHref)
	}
	status := http.StatusCreated
	if parent.fault == "access-accept-status-200" {
		status = http.StatusOK
	}
	if parent.fault == "access-accept-status-204" {
		status = http.StatusNoContent
	}
	if calendar.mount != "" {
		w.Header().Set("Location", "http://"+r.Host+calendar.mount)
	}
	w.WriteHeader(status)
	return true
}

func (f *strictResourceSharingAccessFakeState) servePost(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	if f.stage == 1 && f.serveAccept(w, r, parent, path, body) {
		return true
	}
	if !strictResourceSharingAccessPath(path) || !strings.HasPrefix(path, "/calendars/alice/") || parent.calendars[path] == "" {
		return false
	}
	return f.serveShare(w, r, parent, path, body)
}

func (f *strictResourceSharingAccessFakeState) servePut(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	if !strictResourceSharingAccessPath(path) || !strings.HasPrefix(path, "/calendars/") {
		return false
	}
	calendar := f.calendarForPath(path)
	if calendar == nil || calendar.mount == "" || !strings.HasPrefix(path, strings.TrimSuffix(calendar.mount, "/")+"/") {
		return false
	}
	name := path[strings.LastIndex(path, "/")+1:]
	if name != "readwrite-write.ics" && name != "readonly-write.ics" {
		return false
	}
	f.record(r, path, body)
	ownerObject := calendar.owner + "/" + name
	fault := parent.fault
	if calendar.access == "read" {
		switch fault {
		case "access-readonly-accepted":
			parent.objects[path] = append([]byte(nil), body...)
			parent.objects[ownerObject] = append([]byte(nil), body...)
			w.WriteHeader(http.StatusCreated)
		case "access-readonly-hidden":
			parent.objects[path] = append([]byte(nil), body...)
			w.WriteHeader(http.StatusForbidden)
		case "access-readonly-owner-hidden":
			parent.objects[ownerObject] = append([]byte(nil), body...)
			w.WriteHeader(http.StatusForbidden)
		case "access-readonly-baseline-change":
			for _, candidate := range []string{calendar.owner + "/baseline.ics", calendar.mount + "/baseline.ics"} {
				parent.objects[candidate] = bytes.Replace(parent.objects[candidate], []byte("Resource sharing access read-only"), []byte("Changed read-only baseline"), 1)
			}
			w.WriteHeader(http.StatusForbidden)
		case "access-readonly-status-500":
			w.WriteHeader(http.StatusInternalServerError)
		case "access-readonly-status-404":
			w.WriteHeader(http.StatusNotFound)
		case "access-readonly-status-405":
			w.WriteHeader(http.StatusMethodNotAllowed)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
		return true
	}
	switch fault {
	case "access-readwrite-refused":
		w.WriteHeader(http.StatusForbidden)
		return true
	case "access-readwrite-owner-missing":
		parent.objects[path] = append([]byte(nil), body...)
	case "access-readwrite-owner-mismatch":
		parent.objects[path] = append([]byte(nil), body...)
		parent.objects[ownerObject] = bytes.Replace(body, []byte("Resource sharing access write read-write"), []byte("Changed owner reflection"), 1)
	case "access-readwrite-mount-mismatch":
		parent.objects[path] = bytes.Replace(body, []byte("Resource sharing access write read-write"), []byte("Changed mount reflection"), 1)
		parent.objects[ownerObject] = append([]byte(nil), body...)
	case "access-readwrite-semantic-rewrite":
		parent.objects[path] = append([]byte(nil), body...)
		parent.objects[ownerObject] = bytes.Replace(body, []byte("Resource sharing access write read-write"), []byte("Resource sharing access write\r\n  read-write"), 1)
	default:
		parent.objects[path] = append([]byte(nil), body...)
		parent.objects[ownerObject] = append([]byte(nil), body...)
	}
	status := http.StatusCreated
	if fault == "access-readwrite-status-200" {
		status = http.StatusOK
	}
	if fault == "access-readwrite-status-204" {
		status = http.StatusNoContent
	}
	w.WriteHeader(status)
	return true
}

func (f *strictResourceSharingAccessFakeState) serveGet(w http.ResponseWriter, parent *strictResourceSharingEnforcementFake, path string) bool {
	if !strictResourceSharingAccessPath(path) || !strings.HasPrefix(path, "/calendars/") {
		return false
	}
	if content, ok := f.hiddenObjects[path]; ok {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
		return true
	}
	if f.hiddenCalendars[path] {
		w.WriteHeader(http.StatusOK)
		return true
	}
	if content, ok := parent.objects[path]; ok {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
		return true
	}
	if parent.calendars[path] != "" {
		w.WriteHeader(http.StatusOK)
		return true
	}
	w.WriteHeader(http.StatusNotFound)
	return true
}

func (f *strictResourceSharingAccessFakeState) serveHiddenPropfind(w http.ResponseWriter, path string) bool {
	if !strictResourceSharingAccessPath(path) || !strings.HasPrefix(path, "/calendars/") {
		return false
	}
	_, object := f.hiddenObjects[path]
	calendar := f.hiddenCalendars[path]
	if !object && !calendar {
		return false
	}
	strictResourceSharingEnforcementStart(w)
	strictResourceSharingEnforcementResponseStart(w, path)
	property := `<D:resourcetype xmlns:D="DAV:"/>`
	if calendar {
		property = `<D:resourcetype xmlns:D="DAV:"><D:collection/></D:resourcetype>`
	}
	strictResourceSharingEnforcementPropstat(w, http.StatusOK, property)
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	return true
}

func (f *strictResourceSharingAccessFakeState) propertyResult(w http.ResponseWriter, path string, name strictSharingPropertyName, value string, code int) {
	strictResourceSharingEnforcementStart(w)
	strictResourceSharingEnforcementResponseStart(w, path)
	strictResourceSharingEnforcementPropstat(w, code, strictResourceSharingAccessPropertyXML(name, value))
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
}

func (f *strictResourceSharingAccessFakeState) serveProppatch(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	if !strictResourceSharingAccessPath(path) || !strings.HasPrefix(path, "/calendars/") {
		return false
	}
	calendar := f.calendarForPath(path)
	if calendar == nil || path != calendar.owner && path != calendar.mount {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	root, err := strictParseXML(body)
	set := strictXMLFirst(root, davNamespace, "set")
	prop := strictXMLFirst(set, davNamespace, "prop")
	if err != nil || prop == nil || len(prop.Children) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	node := prop.Children[0]
	name := strictSharingPropertyName{space: node.Name.Space, local: node.Name.Local}
	value := strings.TrimSpace(strictXMLText(node))
	f.record(r, path, body)
	fault := parent.fault
	if name.space == strictResourceSharingAccessPropertyNamespace && name.local == "per-instance" {
		if fault == "access-dead-high-level-refused" {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		code := http.StatusOK
		switch fault {
		case "access-dead-refused":
			code = http.StatusForbidden
		case "access-dead-propagated":
			calendar.dead[path] = value
			calendar.dead[calendar.owner] = value
		case "access-dead-readback-missing":
		case "access-dead-refused-mutation":
			code = http.StatusForbidden
			calendar.dead[path] = value
		case "access-dead-owner-mutation":
			calendar.dead[path] = value
			calendar.dead[calendar.owner] = "wrong-owner-dead-value"
		default:
			calendar.dead[path] = value
		}
		f.propertyResult(w, path, name, value, code)
		return true
	}
	if name.space == davNamespace && name.local == "displayname" {
		if fault == "access-live-high-level-refused" {
			w.WriteHeader(http.StatusForbidden)
			return true
		}
		code := http.StatusOK
		switch fault {
		case "access-live-refused":
			code = http.StatusForbidden
		case "access-live-per-instance":
			calendar.display[path] = value
		case "access-live-refused-mutation":
			code = http.StatusForbidden
			calendar.display[path] = value
		case "access-live-readback-missing":
		case "access-live-owner-mismatch":
			calendar.display[path] = value
			calendar.display[calendar.owner] = "wrong-owner-live-value"
		default:
			calendar.display[path] = value
			calendar.display[calendar.owner] = value
		}
		f.propertyResult(w, path, name, value, code)
		return true
	}
	f.propertyResult(w, path, name, value, http.StatusForbidden)
	return true
}

func (f *strictResourceSharingAccessFakeState) serveDelete(w http.ResponseWriter, parent *strictResourceSharingEnforcementFake, path string) bool {
	if !strictResourceSharingAccessPath(path) || !strings.HasPrefix(path, "/calendars/") {
		return false
	}
	calendar := f.calendarForPath(path)
	if calendar != nil && parent.fault == "access-cleanup-refused" && path == calendar.owner && parent.calendars[path] != "" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if calendar != nil && parent.transfer != nil && parent.fault == "access-cleanup-hidden" && path == calendar.owner && parent.calendars[path] != "" {
		f.hiddenCalendars[path] = true
		delete(parent.calendars, path)
		delete(parent.acls, path)
		for candidate := range parent.objects {
			if strings.HasPrefix(candidate, strings.TrimSuffix(path, "/")+"/") {
				delete(parent.objects, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	if calendar != nil && parent.transfer == nil && parent.fault == "access-cleanup-hidden" && path == calendar.owner+"/baseline.ics" {
		f.hiddenObjects[path] = append([]byte(nil), parent.objects[path]...)
		delete(parent.objects, path)
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	if calendar != nil {
		delete(calendar.display, path)
		delete(calendar.dead, path)
		if path == calendar.mount {
			delete(f.mounts, path)
			calendar.mount = ""
		}
		if path == calendar.owner {
			delete(f.calendars, path)
			if f.current == path {
				f.current = ""
				f.stage = 0
			}
		}
	}
	return false
}
