package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

type strictResourceSharingAcceptRequest struct {
	profile     string
	target      string
	contentType string
	body        []byte
}

func strictResourceSharingAcceptPath(path string) bool {
	return strings.Contains(path, "strict-resource-sharing-accept")
}

func strictResourceSharingAcceptNamespace(path string) string {
	name := path[strings.LastIndex(path, "/")+1:]
	const marker = "strict-resource-sharing-accept-"
	if index := strings.Index(name, marker); index > 0 {
		return strings.TrimSuffix(name[:index], "-")
	}
	return "caldavtest-accept"
}

func strictResourceSharingAcceptProfileName(path string) string {
	name := path[strings.LastIndex(path, "/")+1:]
	const marker = "strict-resource-sharing-accept-"
	if index := strings.Index(name, marker); index >= 0 {
		rest := name[index+len(marker):]
		if strings.HasPrefix(rest, "invalid-") || strings.HasPrefix(rest, "decline-") || strings.HasPrefix(rest, "delete-") {
			return rest
		}
		if strings.HasPrefix(rest, "full") {
			return "full"
		}
		if strings.HasPrefix(rest, "minimal") {
			return "minimal"
		}
	}
	return "full"
}

func (f *strictResourceSharingEnforcementFake) acceptInviteProperty(path string) (string, int) {
	if status := f.acceptStatuses[path]; status != "" {
		access := f.acceptAccess[path]
		return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:` + status + `/><D:share-access><D:` + access + `/></D:share-access><D:prop><D:displayname>` + xmlEsc(f.fixtureToken) + `</D:displayname></D:prop><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment></D:sharee></D:invite>`, http.StatusOK
	}
	switch f.fault {
	case "initial-invite-nonempty":
		return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`, http.StatusOK
	case "invite-omitted":
		return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) acceptAccessProperty(path string) (string, int) {
	if access := f.shareAccess[path]; access != "" {
		return access, http.StatusOK
	}
	if f.acceptStatuses[path] != "" {
		return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
	}
	switch f.fault {
	case "explicit-not-shared":
		return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK
	case "initial-access-shared-owner":
		return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
	}
	return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound
}

func (f *strictResourceSharingEnforcementFake) acceptShareURIProperty(path string) (string, int) {
	if f.acceptMounts[f.acceptCurrentCalendar] != path || f.fault == "accept-share-uri-absent" {
		return `<D:share-resource-uri xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	f.acceptShareURIReads[path]++
	value := f.acceptCurrentCalendar
	switch f.fault {
	case "accept-share-uri-wrong", "accept-share-uri-unstable":
		if f.fault == "accept-share-uri-wrong" || f.acceptShareURIReads[path] > 2 {
			value = "/calendars/alice/original"
		}
	case "accept-share-uri-urn":
		value = "urn:uuid:" + strictResourceSharingAcceptNamespace(f.acceptCurrentCalendar)
	}
	if f.fault == "accept-share-uri-multiple" {
		return `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(value) + `</D:href><D:href>` + xmlEsc(value) + `</D:href></D:share-resource-uri>`, http.StatusOK
	}
	if f.fault == "accept-share-uri-direct" {
		return `<D:share-resource-uri xmlns:D="DAV:">` + xmlEsc(value) + `</D:share-resource-uri>`, http.StatusOK
	}
	return `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(value) + `</D:href></D:share-resource-uri>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) acceptReplyTarget(path string) string {
	namespace := strictResourceSharingAcceptNamespace(path)
	profile := strictResourceSharingAcceptProfileName(path)
	target := "/notifications/bob/" + namespace + "-" + profile + "-reply"
	switch f.fault {
	case "accept-reply-absolute-path":
		return target
	case "accept-reply-absolute-url":
		return "http://" + f.acceptHost + target
	case "accept-reply-cross-origin":
		return "http://example.test/reply"
	default:
		return "?invite-reply"
	}
}

func (f *strictResourceSharingEnforcementFake) acceptInitialNotification(path string) (string, strictResourceSharingEnforcementNotification) {
	collection := strictResourceSharingEnforcementNotifications("bob")
	namespace := strictResourceSharingAcceptNamespace(path)
	profile := strictResourceSharingAcceptProfileName(path)
	href := fmt.Sprintf("%s/%s-%s-invite.xml", collection, namespace, profile)
	resource := path
	if f.fault == "accept-share-uri-urn" {
		resource = "urn:uuid:" + namespace
	}
	reply := ""
	if f.fault != "accept-invite-missing-reply-url" {
		reply = `<D:reply-url><D:href>` + xmlEsc(f.acceptReplyTarget(path)) + `</D:href></D:reply-url>`
	}
	body := `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-08-08T00:00:00Z</D:dtstamp><D:share-invite-notification><D:principal><D:href>/principals/alice/</D:href></D:principal><D:invite-noresponse/><D:sharer-resource-uri><D:href>` + xmlEsc(resource) + `</D:href></D:sharer-resource-uri><D:share-access><D:read/></D:share-access><D:prop><D:resourcetype><D:collection/><C:calendar xmlns:C="urn:ietf:params:xml:ns:caldav"/></D:resourcetype></D:prop>` + reply + `<D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment></D:share-invite-notification></D:notification>`
	return href, strictResourceSharingEnforcementNotification{body: body, property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`}
}

func (f *strictResourceSharingEnforcementFake) serveAcceptShare(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	inputs := strictResourceSharingMutationInputs(root)
	if len(inputs) != 1 || inputs[0].href != strictResourceSharingEnforcementUserPath("bob") || inputs[0].access != "read" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.acceptCurrentCalendar = path
	f.acceptProfile = strictResourceSharingAcceptProfileName(path)
	f.acceptHost = r.Host
	f.acceptStage = 0
	f.fixtureToken = strictXMLText(strictXMLDescendant(root, davNamespace, "comment"))
	status := "invite-noresponse"
	if f.fault == "accept-instant" {
		status = "invite-accepted"
	}
	access := "read"
	if f.fault == "accept-addition-wrong-access" {
		access = "read-write"
	}
	f.acceptStatuses[path] = status
	f.acceptAccess[path] = access
	if f.fault == "accept-preaccept-mount" {
		f.acceptCreateMount(path)
	}
	if f.fault != "accept-instant" && f.fault != "accept-missing-invite" {
		href, notification := f.acceptInitialNotification(path)
		collection := strictResourceSharingEnforcementNotifications("bob")
		f.notificationsByUser[collection][href] = notification
		f.acceptInviteHrefs[path] = href
	}
	f.acceptInvalidPrepare(path)
	f.acceptStage = 1
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictResourceSharingEnforcementFake) acceptDefaultMount(path string) string {
	namespace := strictResourceSharingAcceptNamespace(path)
	profile := strictResourceSharingAcceptProfileName(path)
	mount := fmt.Sprintf("/calendars/bob/%s-%s-mount", namespace, profile)
	if f.fault == "accept-slug-honored" && profile == "full" {
		mount = fmt.Sprintf("/calendars/bob/%s-Tech-meetups", namespace)
	}
	return mount
}

func (f *strictResourceSharingEnforcementFake) acceptCreateMountAt(path, mount string) {
	f.calendars[mount] = "bob"
	f.acls[mount] = strictResourceSharingEnforcementACL("bob")
	f.shareAccess[mount] = `<D:share-access xmlns:D="DAV:"><D:read/></D:share-access>`
	for candidate, content := range f.objects {
		if !strings.HasPrefix(candidate, path+"/") {
			continue
		}
		copyOfContent := append([]byte(nil), content...)
		if f.fault == "accept-mount-data-mismatch" {
			copyOfContent = bytes.Replace(copyOfContent, []byte("Resource sharing accept "), []byte("Changed mount "), 1)
		}
		f.objects[mount+strings.TrimPrefix(candidate, path)] = copyOfContent
	}
}

func (f *strictResourceSharingEnforcementFake) acceptCreateMount(path string) string {
	mount := f.acceptDefaultMount(path)
	if f.fault == "accept-location-mismatch" {
		mount += "-actual"
	}
	f.acceptCreateMountAt(path, mount)
	f.acceptMounts[path] = mount
	return mount
}

func (f *strictResourceSharingEnforcementFake) acceptOwnerReply(path string) (string, strictResourceSharingEnforcementNotification) {
	collection := strictResourceSharingEnforcementNotifications("alice")
	namespace := strictResourceSharingAcceptNamespace(path)
	profile := strictResourceSharingAcceptProfileName(path)
	href := fmt.Sprintf("%s/%s-%s-reply.xml", collection, namespace, profile)
	if f.fault == "accept-owner-reply-malformed" {
		return href, strictResourceSharingEnforcementNotification{body: "not-xml", property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-reply-notification/></CS:notificationtype>`}
	}
	sharee := "/principals/bob/"
	if f.fault == "accept-owner-reply-wrong-sharee" {
		sharee = "/principals/alice/"
	}
	status := "invite-accepted"
	if f.fault == "accept-owner-reply-wrong-status" {
		status = "invite-declined"
	}
	resource := path
	if profile == "full" {
		resource = "http://" + f.acceptHost + path
	}
	if f.fault == "accept-owner-reply-wrong-href" {
		resource = "/calendars/alice/original"
	}
	shareeXML := ""
	if f.fault != "accept-owner-reply-missing-sharee" {
		shareeXML = `<D:sharee><D:href>` + sharee + `</D:href><D:` + status + `/></D:sharee>`
	}
	resourceXML := ""
	if f.fault != "accept-owner-reply-missing-href" {
		resourceXML = `<D:href>` + xmlEsc(resource) + `</D:href>`
	}
	comment := ""
	if f.fault == "accept-owner-reply-wrong-comment" {
		comment = "Wrong comment"
	} else if f.fault != "accept-owner-comment-omitted" {
		for _, request := range f.acceptRequests {
			if request.profile != profile {
				continue
			}
			root, err := strictParseXML(request.body)
			if err == nil {
				comment = strictXMLText(strictXMLFirst(root, davNamespace, "comment"))
			}
		}
	}
	commentXML := ""
	if comment != "" {
		commentXML = `<D:comment>` + xmlEsc(comment) + `</D:comment>`
	}
	body := `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-08-08T00:01:00Z</D:dtstamp><D:share-reply-notification>` + shareeXML + resourceXML + commentXML + `</D:share-reply-notification></D:notification>`
	contentType := ""
	if f.fault == "accept-owner-media-xml" {
		contentType = "application/xml"
	}
	if f.fault == "accept-owner-media-absent" {
		contentType = "-"
	}
	return href, strictResourceSharingEnforcementNotification{body: body, property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-reply-notification/></CS:notificationtype>`, contentType: contentType}
}

func (f *strictResourceSharingEnforcementFake) serveAcceptReply(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	if strings.HasPrefix(f.acceptProfile, "decline-") {
		f.serveDeclineReply(w, r, path, body)
		return
	}
	if strings.HasPrefix(f.acceptProfile, "invalid-") {
		f.serveAcceptInvalidReply(w, r, path, body)
		return
	}
	owner := f.acceptCurrentCalendar
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "invite-reply" || strictXMLFirst(root, davNamespace, "invite-accepted") == nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	createIn := strictXMLFirst(root, davNamespace, "create-in")
	if createIn == nil || len(strictXMLChildren(createIn, davNamespace, "href")) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.acceptRequests = append(f.acceptRequests, strictResourceSharingAcceptRequest{profile: f.acceptProfile, target: r.URL.RequestURI(), contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), body...)})
	mount := ""
	if f.fault != "accept-mount-missing" && f.fault != "accept-non2xx" {
		mount = f.acceptCreateMount(owner)
		if f.fault == "accept-mount-ambiguous" {
			f.acceptCreateMountAt(owner, mount+"-extra")
		}
	}
	status := http.StatusCreated
	switch f.fault {
	case "accept-status-200":
		status = http.StatusOK
	case "accept-status-204":
		status = http.StatusNoContent
	case "accept-non2xx":
		status = http.StatusInternalServerError
	}
	ownerStatus := "invite-accepted"
	if f.fault == "accept-owner-status-retained" {
		ownerStatus = "invite-noresponse"
	}
	f.acceptStatuses[owner] = ownerStatus
	access := "read"
	if f.fault == "accept-owner-access-changed" {
		access = "read-write"
	}
	f.acceptAccess[owner] = access
	if f.fault == "accept-owner-object-changed" {
		object := owner + "/baseline.ics"
		f.objects[object] = bytes.Replace(f.objects[object], []byte("Resource sharing accept "), []byte("Changed owner "), 1)
	}
	if f.fault != "accept-initial-invite-retained" {
		collection := strictResourceSharingEnforcementNotifications("bob")
		delete(f.notificationsByUser[collection], f.acceptInviteHrefs[owner])
	}
	if f.fault != "accept-owner-reply-absent" && f.fault != "accept-owner-notifications-missing" {
		href, notification := f.acceptOwnerReply(owner)
		collection := strictResourceSharingEnforcementNotifications("alice")
		f.notificationsByUser[collection][href] = notification
		f.acceptOwnerReplyHrefs[owner] = href
		if f.fault == "accept-owner-reply-multiple" {
			f.notificationsByUser[collection][strings.TrimSuffix(href, ".xml")+"-extra.xml"] = notification
		}
	}
	if f.fault == "accept-owner-unrelated-notification" || f.fault == "accept-second-unrelated-notification" {
		user := "alice"
		if f.fault == "accept-second-unrelated-notification" {
			user = "bob"
		}
		collection := strictResourceSharingEnforcementNotifications(user)
		href := collection + "/existing.xml"
		notification := f.notificationsByUser[collection][href]
		notification.body = strings.Replace(notification.body, "Existing "+user, "Changed by accept", 1)
		f.notificationsByUser[collection][href] = notification
	}
	f.acceptStage = 2
	if mount == "" {
		mount = f.acceptDefaultMount(owner)
	}
	location := "http://" + f.acceptHost + mount
	switch f.fault {
	case "accept-relative-location":
		location = mount
	case "accept-cross-origin-location":
		location = "http://example.test" + mount
	case "accept-outside-home-location":
		location = "http://" + f.acceptHost + "/calendars/alice/" + strictResourceSharingAcceptNamespace(owner) + "-mount"
	case "accept-location-mismatch":
		location = "http://" + f.acceptHost + strings.TrimSuffix(mount, "-actual")
	case "accept-location-query":
		location += "?version=1"
	}
	if f.fault == "accept-multiple-location" {
		w.Header().Add("Location", location)
		w.Header().Add("Location", location+"-extra")
	} else if f.fault != "accept-missing-location" && f.fault != "accept-non2xx" {
		w.Header().Set("Location", location)
	}
	w.WriteHeader(status)
}

func (f *strictResourceSharingEnforcementFake) serveAcceptDelete(w http.ResponseWriter, r *http.Request, path string) bool {
	if (strings.HasPrefix(f.acceptProfile, "decline-") || strings.HasPrefix(f.acceptProfile, "delete-")) && f.serveDeclineDelete(w, path) {
		return true
	}
	if strings.HasPrefix(f.acceptProfile, "invalid-") && f.serveAcceptInvalidDelete(w, path) {
		return true
	}
	if path == f.acceptCurrentCalendar && f.calendars[path] != "" && (f.fault == "accept-owner-unrelated-notification" || f.fault == "accept-second-unrelated-notification") {
		for href, value := range f.originalNotifications {
			collection := href[:strings.LastIndex(href, "/")]
			parts := strings.SplitN(value, "\x00", 2)
			if len(parts) == 2 {
				f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: parts[0], property: parts[1]}
			}
		}
	}
	if path == f.acceptMounts[f.acceptCurrentCalendar] {
		switch f.fault {
		case "accept-mount-cleanup-refused":
			w.WriteHeader(http.StatusForbidden)
			return true
		case "accept-mount-cleanup-hidden":
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	if strings.HasPrefix(path, "/notifications/") && strictResourceSharingEnforcementResidual(path) {
		switch f.fault {
		case "accept-notification-cleanup-refused":
			w.WriteHeader(http.StatusForbidden)
			return true
		case "accept-notification-cleanup-hidden":
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	_ = r
	return false
}
