package groups

import (
	"bytes"
	"net/http"
	"strings"
)

type strictResourceSharingDeclineRequest struct {
	profile     string
	method      string
	target      string
	contentType string
	body        []byte
}

func (f *strictResourceSharingEnforcementFake) declineFault(suffix string) bool {
	return f.fault == f.acceptProfile+"-"+suffix
}

func (f *strictResourceSharingEnforcementFake) declineComment(profile string) string {
	for _, request := range f.declineRequests {
		if request.profile != profile || request.method != http.MethodPost {
			continue
		}
		root, err := strictParseXML(request.body)
		if err == nil {
			return strictXMLText(strictXMLFirst(root, davNamespace, "comment"))
		}
	}
	return ""
}

func (f *strictResourceSharingEnforcementFake) declineOwnerReply(owner string) {
	if f.declineFault("owner-reply-absent") || f.fault == "accept-owner-notifications-missing" {
		return
	}
	profile := f.acceptProfile
	collection := strictResourceSharingEnforcementNotifications("alice")
	namespace := strictResourceSharingAcceptNamespace(owner)
	href := collection + "/" + namespace + "-" + profile + "-reply.xml"
	if f.declineFault("owner-reply-malformed") {
		f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: "not-xml", property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-reply-notification/></CS:notificationtype>`}
		f.acceptOwnerReplyHrefs[owner] = href
		return
	}
	sharee := "/principals/bob/"
	if f.declineFault("owner-reply-wrong-sharee") {
		sharee = "/principals/alice/"
	}
	status := "invite-declined"
	if f.declineFault("owner-reply-wrong-status") {
		status = "invite-accepted"
	}
	resource := owner
	if profile == "decline-full" {
		resource = "http://" + f.acceptHost + owner
	}
	if f.declineFault("owner-reply-wrong-href") {
		resource = "/calendars/alice/original"
	}
	comment := f.declineComment(profile)
	if f.declineFault("owner-reply-wrong-comment") {
		comment = "Wrong comment"
	}
	if f.declineFault("owner-comment-omitted") {
		comment = ""
	}
	commentXML := ""
	if comment != "" {
		commentXML = `<D:comment>` + xmlEsc(comment) + `</D:comment>`
	}
	body := `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-08-08T00:01:00Z</D:dtstamp><D:share-reply-notification><D:sharee><D:href>` + sharee + `</D:href><D:` + status + `/></D:sharee><D:href>` + xmlEsc(resource) + `</D:href>` + commentXML + `</D:share-reply-notification></D:notification>`
	contentType := ""
	if f.declineFault("owner-media-xml") {
		contentType = "application/xml"
	}
	if f.declineFault("owner-media-absent") {
		contentType = "-"
	}
	notification := strictResourceSharingEnforcementNotification{body: body, property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-reply-notification/></CS:notificationtype>`, contentType: contentType}
	f.notificationsByUser[collection][href] = notification
	f.acceptOwnerReplyHrefs[owner] = href
	if f.declineFault("owner-reply-multiple") {
		f.notificationsByUser[collection][strings.TrimSuffix(href, ".xml")+"-extra.xml"] = notification
	}
}

func (f *strictResourceSharingEnforcementFake) declineSecondNotification(owner string) {
	collection := strictResourceSharingEnforcementNotifications("bob")
	href := collection + "/caldavtest-" + strictResourceSharingAcceptNamespace(owner) + "-unexpected.xml"
	f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: `<D:notification xmlns:D="DAV:"><D:comment>Unexpected decline/delete</D:comment></D:notification>`, property: `<CS:notificationtype xmlns:CS="` + csNS + `"/>`}
}

func (f *strictResourceSharingEnforcementFake) declinePreexistingNotification() {
	collection := strictResourceSharingEnforcementNotifications("alice")
	href := collection + "/existing.xml"
	notification := f.notificationsByUser[collection][href]
	notification.body = strings.Replace(notification.body, "Existing alice", "Changed by decline/delete", 1)
	f.notificationsByUser[collection][href] = notification
}

func (f *strictResourceSharingEnforcementFake) serveDeclineReply(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	owner := f.acceptCurrentCalendar
	profile := f.acceptProfile
	f.declineRequests = append(f.declineRequests, strictResourceSharingDeclineRequest{profile: profile, method: http.MethodPost, target: r.URL.RequestURI(), contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), body...)})
	f.acceptStage = 2
	status := http.StatusNoContent
	if profile == "decline-minimal" {
		status = http.StatusOK
	}
	if f.declineFault("status-200") {
		status = http.StatusOK
	}
	if f.declineFault("status-202") {
		status = http.StatusAccepted
	}
	if f.declineFault("status-204") {
		status = http.StatusNoContent
	}
	if f.declineFault("status-500") {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if f.declineFault("mount") {
		f.acceptCreateMount(owner)
	}
	ownerStatus := "invite-declined"
	if f.declineFault("owner-status-retained") {
		ownerStatus = "invite-noresponse"
	}
	f.acceptStatuses[owner] = ownerStatus
	f.acceptAccess[owner] = "read"
	if f.declineFault("object-change") {
		object := owner + "/baseline.ics"
		f.objects[object] = bytes.Replace(f.objects[object], []byte("Resource sharing accept "), []byte("Changed decline "), 1)
	}
	if !f.declineFault("invite-retained") {
		collection := strictResourceSharingEnforcementNotifications("bob")
		delete(f.notificationsByUser[collection], f.acceptInviteHrefs[owner])
	}
	f.declineOwnerReply(owner)
	if f.declineFault("second-notification") {
		f.declineSecondNotification(owner)
	}
	if f.declineFault("preexisting-notification") {
		f.declinePreexistingNotification()
	}
	if f.declineFault("location") {
		w.Header().Set("Location", "http://"+f.acceptHost+"/calendars/bob/not-followed")
	}
	w.WriteHeader(status)
	_ = path
}

func (f *strictResourceSharingEnforcementFake) serveDeclineDelete(w http.ResponseWriter, path string) bool {
	owner := f.acceptCurrentCalendar
	if f.acceptProfile == "delete-silent" && path == f.acceptInviteHrefs[owner] && !f.declineDeleteSeen[owner] {
		if f.declineDeleteSeen == nil {
			f.declineDeleteSeen = map[string]bool{}
		}
		f.declineDeleteSeen[owner] = true
		f.declineRequests = append(f.declineRequests, strictResourceSharingDeclineRequest{profile: f.acceptProfile, method: http.MethodDelete, target: path})
		status := http.StatusNoContent
		if f.declineFault("status-200") {
			status = http.StatusOK
		}
		if f.declineFault("status-500") {
			w.WriteHeader(http.StatusInternalServerError)
			return true
		}
		if !f.declineFault("hidden") {
			collection := strictResourceSharingEnforcementNotifications("bob")
			delete(f.notificationsByUser[collection], path)
		}
		switch {
		case f.declineFault("owner-reply"):
			f.declineOwnerReply(owner)
		case f.declineFault("owner-status-declined"):
			f.acceptStatuses[owner] = "invite-declined"
		case f.declineFault("owner-status-noreply"):
			f.acceptStatuses[owner] = "invite-noreply"
		case f.declineFault("mount"):
			f.acceptCreateMount(owner)
		case f.declineFault("object-change"):
			object := owner + "/baseline.ics"
			f.objects[object] = bytes.Replace(f.objects[object], []byte("Resource sharing accept "), []byte("Changed delete "), 1)
		case f.declineFault("second-notification"):
			f.declineSecondNotification(owner)
		case f.declineFault("preexisting-notification"):
			f.declinePreexistingNotification()
		}
		w.WriteHeader(status)
		return true
	}
	if path == owner && f.declineFault("preexisting-notification") {
		for href, value := range f.originalNotifications {
			collection := href[:strings.LastIndex(href, "/")]
			parts := strings.SplitN(value, "\x00", 2)
			if len(parts) == 2 {
				f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: parts[0], property: parts[1]}
			}
		}
	}
	if path == f.acceptMounts[owner] {
		switch {
		case f.declineFault("mount-cleanup-refused"):
			w.WriteHeader(http.StatusForbidden)
			return true
		case f.declineFault("mount-cleanup-hidden"):
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	if strings.HasPrefix(path, "/notifications/") && strictResourceSharingEnforcementResidual(path) {
		switch {
		case f.declineFault("notification-cleanup-refused"):
			w.WriteHeader(http.StatusForbidden)
			return true
		case f.declineFault("notification-cleanup-hidden"):
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	return false
}
