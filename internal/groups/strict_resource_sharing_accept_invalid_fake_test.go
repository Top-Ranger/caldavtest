package groups

import (
	"bytes"
	"net/http"
	"strings"
)

type strictResourceSharingAcceptInvalidRequest struct {
	profile            string
	target             string
	contentType        string
	contentTypePresent bool
	body               []byte
}

func (f *strictResourceSharingEnforcementFake) acceptInvalidPrepare(path string) {
	if f.acceptProfile == "invalid-read-only-target" && f.fault == "invalid-read-only-target-writable" {
		f.granted[path] = true
	}
}

func (f *strictResourceSharingEnforcementFake) acceptInvalidFault(suffix string) bool {
	return f.fault == f.acceptProfile+"-"+suffix
}

func (f *strictResourceSharingEnforcementFake) acceptInvalidDefaultStatus(profile string) int {
	switch profile {
	case "invalid-missing-target":
		return http.StatusNotFound
	case "invalid-non-collection-target":
		return http.StatusConflict
	case "invalid-read-only-target", "invalid-cross-origin-target":
		return http.StatusForbidden
	case "invalid-wrong-media", "invalid-missing-media":
		return http.StatusUnsupportedMediaType
	default:
		return http.StatusBadRequest
	}
}

func (f *strictResourceSharingEnforcementFake) acceptInvalidOwnerReply(owner string) {
	if f.acceptInvalidFault("owner-reply-absent") || f.fault == "accept-owner-notifications-missing" {
		return
	}
	href, notification := f.acceptOwnerReply(owner)
	collection := strictResourceSharingEnforcementNotifications("alice")
	f.notificationsByUser[collection][href] = notification
	f.acceptOwnerReplyHrefs[owner] = href
}

func (f *strictResourceSharingEnforcementFake) acceptInvalidSucceed(w http.ResponseWriter, owner, profile string, status int) {
	mount := f.acceptDefaultMount(owner)
	if !f.acceptInvalidFault("mount-missing") {
		f.acceptCreateMountAt(owner, mount)
		f.acceptMounts[owner] = mount
	}
	ownerStatus := "invite-accepted"
	if f.acceptInvalidFault("owner-status-retained") {
		ownerStatus = "invite-noresponse"
	}
	f.acceptStatuses[owner] = ownerStatus
	f.acceptAccess[owner] = "read"
	if f.acceptInvalidFault("object-change") {
		object := owner + "/baseline.ics"
		f.objects[object] = bytes.Replace(f.objects[object], []byte("Resource sharing accept "), []byte("Changed invalid "), 1)
	}
	if !f.acceptInvalidFault("invite-retained") {
		collection := strictResourceSharingEnforcementNotifications("bob")
		delete(f.notificationsByUser[collection], f.acceptInviteHrefs[owner])
	}
	f.acceptInvalidOwnerReply(owner)
	location := "http://" + f.acceptHost + mount
	if f.acceptInvalidFault("relative-location") {
		location = mount
	}
	if !f.acceptInvalidFault("missing-location") {
		w.Header().Set("Location", location)
	}
	w.WriteHeader(status)
	_ = profile
}

func (f *strictResourceSharingEnforcementFake) serveAcceptInvalidReply(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	owner := f.acceptCurrentCalendar
	profile := f.acceptProfile
	_, present := r.Header[http.CanonicalHeaderKey("Content-Type")]
	f.acceptInvalidRequests = append(f.acceptInvalidRequests, strictResourceSharingAcceptInvalidRequest{profile: profile, target: r.URL.RequestURI(), contentType: r.Header.Get("Content-Type"), contentTypePresent: present, body: append([]byte(nil), body...)})
	f.acceptStage = 2
	if profile == "invalid-control" || profile == "invalid-wrong-media" && f.acceptInvalidFault("accepted") || profile == "invalid-missing-media" && f.acceptInvalidFault("accepted") {
		status := http.StatusCreated
		if f.acceptInvalidFault("status-200") {
			status = http.StatusOK
		}
		f.acceptInvalidSucceed(w, owner, profile, status)
		return
	}
	if f.acceptInvalidFault("status-accepted") {
		w.WriteHeader(http.StatusCreated)
		return
	}
	status := f.acceptInvalidDefaultStatus(profile)
	if f.acceptInvalidFault("status-400") {
		status = http.StatusBadRequest
	}
	switch {
	case f.acceptInvalidFault("mount"):
		f.acceptCreateMount(owner)
	case f.acceptInvalidFault("owner-status"):
		f.acceptStatuses[owner] = "invite-accepted"
		f.acceptAccess[owner] = "read"
	case f.acceptInvalidFault("owner-reply"):
		f.acceptInvalidOwnerReply(owner)
	case f.acceptInvalidFault("invite-removed"):
		collection := strictResourceSharingEnforcementNotifications("bob")
		delete(f.notificationsByUser[collection], f.acceptInviteHrefs[owner])
	case f.acceptInvalidFault("object-change"):
		object := owner + "/baseline.ics"
		f.objects[object] = bytes.Replace(f.objects[object], []byte("Resource sharing accept "), []byte("Changed invalid "), 1)
	case f.acceptInvalidFault("second-notification"):
		collection := strictResourceSharingEnforcementNotifications("bob")
		href := collection + "/caldavtest-" + strictResourceSharingAcceptNamespace(owner) + "-unexpected.xml"
		f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: `<D:notification xmlns:D="DAV:"><D:comment>Unexpected invalid reply</D:comment></D:notification>`, property: `<CS:notificationtype xmlns:CS="` + csNS + `"/>`}
	case f.acceptInvalidFault("preexisting-notification"):
		collection := strictResourceSharingEnforcementNotifications("alice")
		href := collection + "/existing.xml"
		notification := f.notificationsByUser[collection][href]
		notification.body = strings.Replace(notification.body, "Existing alice", "Changed by invalid reply", 1)
		f.notificationsByUser[collection][href] = notification
	}
	w.WriteHeader(status)
	_ = path
}

func (f *strictResourceSharingEnforcementFake) serveAcceptInvalidDelete(w http.ResponseWriter, path string) bool {
	if path == f.acceptCurrentCalendar && f.acceptInvalidFault("preexisting-notification") {
		for href, value := range f.originalNotifications {
			collection := href[:strings.LastIndex(href, "/")]
			parts := strings.SplitN(value, "\x00", 2)
			if len(parts) == 2 {
				f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: parts[0], property: parts[1]}
			}
		}
	}
	if path == f.acceptMounts[f.acceptCurrentCalendar] {
		switch {
		case f.acceptInvalidFault("mount-cleanup-refused"):
			w.WriteHeader(http.StatusForbidden)
			return true
		case f.acceptInvalidFault("mount-cleanup-hidden"):
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	if strings.HasPrefix(path, "/notifications/") && strictResourceSharingEnforcementResidual(path) {
		switch {
		case f.acceptInvalidFault("notification-cleanup-refused"):
			w.WriteHeader(http.StatusForbidden)
			return true
		case f.acceptInvalidFault("notification-cleanup-hidden"):
			w.WriteHeader(http.StatusNoContent)
			return true
		}
	}
	return false
}
