package groups

import (
	"fmt"
	"net/http"
	"strings"
)

func strictResourceSharingInvitePath(path string) bool {
	return strings.Contains(path, "strict-resource-sharing-invite-notifications")
}

func strictResourceSharingInviteNamespace(path string) string {
	name := path[strings.LastIndex(path, "/")+1:]
	const marker = "strict-resource-sharing-invite-notifications"
	if index := strings.Index(name, marker); index > 0 {
		return strings.TrimSuffix(name[:index], "-")
	}
	return "caldavtest-invite"
}

func (f *strictResourceSharingEnforcementFake) inviteNotificationAccessProperty(path string) (string, int) {
	if f.inviteStatuses[path] == "" {
		if f.inviteStage == 0 {
			switch f.fault {
			case "explicit-not-shared":
				return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK
			case "initial-access-shared-owner":
				return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
			}
		}
		return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) inviteNotificationInviteProperty(path string) (string, int) {
	status := f.inviteStatuses[path]
	if status == "" {
		if f.inviteStage == 0 {
			switch f.fault {
			case "initial-invite-nonempty":
				return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/charlie/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`, http.StatusOK
			case "invite-omitted":
				return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
			}
		}
		if f.fault == "invite-omitted" {
			return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
		}
		return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK
	}
	if f.inviteStage == 1 {
		f.inviteReads[path]++
		if f.inviteReads[path] == 2 && (f.fault == "invite-accepted-observed" || f.fault == "invite-accepted-reply-url") {
			f.inviteStatuses[path] = "invite-accepted"
			status = "invite-accepted"
		}
	}
	access := f.inviteAccess[path]
	return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:` + status + `/><D:share-access><D:` + access + `/></D:share-access><D:prop><D:displayname>` + xmlEsc(f.fixtureToken) + `</D:displayname></D:prop><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment></D:sharee></D:invite>`, http.StatusOK
}

func strictResourceSharingInviteToggle(status string) string {
	if status == "invite-accepted" {
		return "invite-noresponse"
	}
	return "invite-accepted"
}

func (f *strictResourceSharingEnforcementFake) inviteNotificationResource(path, stage string) string {
	namespace := strictResourceSharingInviteNamespace(path)
	identifier := path
	element := "sharer-resource-uri"
	direct := false
	both := false
	switch f.fault {
	case "invite-uri-share-resource":
		element = "share-resource-uri"
	case "invite-uri-urn":
		identifier = "urn:uuid:" + namespace
	case "invite-uri-unstable":
		identifier = "urn:uuid:" + namespace + "-" + stage
	case "invite-uri-direct":
		direct = true
	case "invite-uri-both":
		both = true
	case "invite-uri-conflict":
		both = true
	case "invite-wrong-resource":
		identifier = "/calendars/alice/original"
	}
	if f.fault == "invite-missing-resource" {
		return ""
	}
	value := "<D:href>" + xmlEsc(identifier) + "</D:href>"
	if direct {
		value = xmlEsc(identifier)
	}
	result := "<D:" + element + ">" + value + "</D:" + element + ">"
	if both {
		other := path
		if f.fault == "invite-uri-conflict" {
			other = "/calendars/alice/original"
		}
		result += `<D:share-resource-uri><D:href>` + xmlEsc(other) + `</D:href></D:share-resource-uri>`
		if element == "share-resource-uri" {
			result = `<D:sharer-resource-uri><D:href>` + xmlEsc(identifier) + `</D:href></D:sharer-resource-uri>` + result
		}
	}
	return result
}

func (f *strictResourceSharingEnforcementFake) inviteNotificationBody(path, stage, status, access string) string {
	if f.fault == "invite-malformed-document" {
		return "not-xml"
	}
	principal := "/principals/alice/"
	if f.fault == "invite-wrong-principal" {
		principal = "/principals/bob/"
	}
	principalXML := ""
	if f.fault != "invite-missing-principal" {
		principalXML = `<D:principal><D:href>` + principal + `</D:href></D:principal>`
	}
	statusXML := "<D:" + status + "/>"
	if f.fault == "invite-multiple-status" {
		statusXML = `<D:invite-noresponse/><D:invite-accepted/>`
	} else if f.fault == "invite-wrong-status-addition" && stage == "addition" || f.fault == "invite-wrong-status-update" && stage == "modification" {
		statusXML = "<D:" + strictResourceSharingInviteToggle(status) + "/>"
	}
	accessXML := access
	if f.fault == "invite-wrong-access-update" && stage == "modification" {
		accessXML = "read"
	}
	accessValue := "<D:" + accessXML + "/>"
	if f.fault == "invite-unknown-access" {
		accessValue = "<D:write/>"
	}
	reply := false
	if status == "invite-noresponse" && access != "no-access" && (stage == "addition" || stage == "modification") {
		reply = true
	}
	if f.fault == "invite-addition-reply-missing" && stage == "addition" {
		reply = false
	}
	if f.fault == "invite-accepted-reply-url" && stage == "modification" || f.fault == "invite-revocation-reply-url" && stage == "revocation" {
		reply = true
	}
	replyXML := ""
	if reply {
		replyXML = `<D:reply-url><D:href>?invite-reply</D:href></D:reply-url>`
	}
	propXML := `<D:prop><D:resourcetype><D:collection/><C:calendar xmlns:C="urn:ietf:params:xml:ns:caldav"/></D:resourcetype></D:prop>`
	commentXML := `<D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment>`
	if f.fault == "invite-no-optional" {
		propXML = ""
		commentXML = ""
	}
	if f.fault == "invite-prop-no-resourcetype" {
		propXML = `<D:prop><D:displayname>Shared calendar</D:displayname></D:prop>`
	}
	return `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-07-07T00:00:00Z</D:dtstamp><D:share-invite-notification>` + principalXML + statusXML + f.inviteNotificationResource(path, stage) + `<D:share-access>` + accessValue + `</D:share-access>` + propXML + replyXML + commentXML + `</D:share-invite-notification></D:notification>`
}

func (f *strictResourceSharingEnforcementFake) inviteNotificationGenerate(path, stage, status, access string) {
	if f.fault == "invite-missing-addition" && stage == "addition" || f.fault == "invite-missing-update" && stage == "modification" || f.fault == "invite-missing-revocation" && stage == "revocation" {
		return
	}
	collection := strictResourceSharingEnforcementNotifications("bob")
	namespace := strictResourceSharingInviteNamespace(path)
	href := fmt.Sprintf("%s/%s-%s.xml", collection, namespace, stage)
	if f.fault == "invite-coalesce-update" {
		href = fmt.Sprintf("%s/%s-coalesced.xml", collection, namespace)
	}
	if f.fault == "invite-coalesce-replace" {
		for _, previous := range f.inviteNotifications[path] {
			delete(f.notificationsByUser[collection], previous)
		}
		f.inviteNotifications[path] = nil
	}
	contentType := ""
	if f.fault == "invite-media-xml" {
		contentType = "application/xml"
	}
	if f.fault == "invite-media-absent" {
		contentType = "-"
	}
	f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{
		body:        f.inviteNotificationBody(path, stage, status, access),
		property:    `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`,
		contentType: contentType,
	}
	seen := false
	for _, previous := range f.inviteNotifications[path] {
		if previous == href {
			seen = true
		}
	}
	if !seen {
		f.inviteNotifications[path] = append(f.inviteNotifications[path], href)
	}
}

func (f *strictResourceSharingEnforcementFake) serveInviteNotificationPost(w http.ResponseWriter, path string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	inputs := strictResourceSharingMutationInputs(root)
	expectedAccess := []string{"read", "read-write", "no-access"}
	stages := []string{"addition", "modification", "revocation"}
	if f.inviteStage < 0 || f.inviteStage >= len(stages) || len(inputs) != 1 || inputs[0].href != strictResourceSharingEnforcementUserPath("bob") || inputs[0].access != expectedAccess[f.inviteStage] {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	stage := stages[f.inviteStage]
	f.fixtureToken = strictXMLText(strictXMLDescendant(root, davNamespace, "comment"))
	status := f.inviteStatuses[path]
	previousStatus := status
	access := inputs[0].access
	switch f.inviteStage {
	case 0:
		status = "invite-noresponse"
		if f.fault == "invite-instant" {
			status = "invite-accepted"
		}
		if f.fault == "invite-addition-wrong-access" {
			access = "read-write"
		}
	case 1:
		if f.fault == "invite-update-owner-status" {
			status = strictResourceSharingInviteToggle(status)
		}
		if f.fault == "invite-update-owner-access" {
			access = "read"
		}
	case 2:
		if f.fault != "invite-revocation-retains" {
			status = ""
			access = "no-access"
		} else {
			access = "read-write"
		}
	}
	f.inviteStatuses[path] = status
	f.inviteAccess[path] = access
	notificationStatus := status
	notificationAccess := access
	if stage == "revocation" {
		notificationStatus = previousStatus
		notificationAccess = "no-access"
	}
	if f.fault == "invite-instant" {
		f.inviteStage++
		w.WriteHeader(http.StatusNoContent)
		return
	}
	f.inviteNotificationGenerate(path, stage, notificationStatus, notificationAccess)
	if f.fault == "invite-unrelated-notification" && stage == "addition" {
		collection := strictResourceSharingEnforcementNotifications("bob")
		existing := f.notificationsByUser[collection][collection+"/existing.xml"]
		existing.body = strings.Replace(existing.body, "Existing bob", "Changed by invite", 1)
		f.notificationsByUser[collection][collection+"/existing.xml"] = existing
	}
	f.inviteStage++
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictResourceSharingEnforcementFake) serveInviteNotificationDelete(w http.ResponseWriter, path string) bool {
	if f.fault == "invite-unrelated-notification" && strictResourceSharingInvitePath(path) && f.calendars[path] != "" {
		collection := strictResourceSharingEnforcementNotifications("bob")
		href := collection + "/existing.xml"
		parts := strings.SplitN(f.originalNotifications[href], "\x00", 2)
		if len(parts) == 2 {
			f.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: parts[0], property: parts[1]}
		}
	}
	if !strings.HasPrefix(path, strictResourceSharingEnforcementNotifications("bob")+"/") || !strictResourceSharingEnforcementResidual(path) {
		return false
	}
	switch f.fault {
	case "invite-cleanup-notification-refused":
		w.WriteHeader(http.StatusForbidden)
		return true
	case "invite-cleanup-notification-hidden":
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}
