package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

func strictResourceSharingInstantPath(path string) bool {
	return strings.Contains(path, "strict-resource-sharing-instant")
}

func (f *strictResourceSharingEnforcementFake) instantInviteProperty(path string) (string, int) {
	if f.instantStage == 0 {
		switch f.fault {
		case "initial-invite-nonempty":
			return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`, http.StatusOK
		case "invite-omitted":
			return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
		}
	}
	if invite := f.invites[path]; invite != "" {
		return invite, http.StatusOK
	}
	if f.fault == "invite-omitted" && f.instantStage == 0 {
		return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) instantAccessProperty(path string) (string, int) {
	if access := f.shareAccess[path]; access != "" {
		return access, http.StatusOK
	}
	if f.instantStage == 0 {
		switch f.fault {
		case "explicit-not-shared":
			return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK
		case "initial-access-shared-owner":
			return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
		}
		return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound
	}
	return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) instantMountPath(path, suffix string) string {
	return "/calendars/bob/" + f.fixtureToken + "-strict-resource-sharing-instant" + suffix
}

func (f *strictResourceSharingEnforcementFake) instantCreateMount(path, suffix string) string {
	mount := f.instantMountPath(path, suffix)
	f.calendars[mount] = "bob"
	f.acls[mount] = strictResourceSharingEnforcementACL("bob")
	f.shareAccess[mount] = `<D:share-access xmlns:D="DAV:"><D:read-write/></D:share-access>`
	if f.fault != "instant-no-share-uri" {
		f.shareResourceURI[mount] = `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(path) + `</D:href></D:share-resource-uri>`
	}
	objects := map[string][]byte{}
	for candidate, content := range f.objects {
		if strings.HasPrefix(candidate, path+"/") {
			objects[mount+strings.TrimPrefix(candidate, path)] = append([]byte(nil), content...)
		}
	}
	for candidate, content := range objects {
		f.objects[candidate] = content
	}
	if suffix == "-mount" {
		f.instantMount = mount
	}
	return mount
}

func (f *strictResourceSharingEnforcementFake) instantNotification(path, user string) {
	collection := strictResourceSharingEnforcementNotifications(user)
	resource := fmt.Sprintf("%s/%s-instant-%s.xml", collection, f.fixtureToken, user)
	f.notificationsByUser[collection][resource] = strictResourceSharingEnforcementNotification{
		body:     `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-05-05T00:00:00Z</D:dtstamp><D:share-invite-notification><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment><D:sharer-resource-uri><D:href>` + xmlEsc(path) + `</D:href></D:sharer-resource-uri></D:share-invite-notification></D:notification>`,
		property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`,
	}
}

func (f *strictResourceSharingEnforcementFake) instantInviteFault() bool {
	switch f.fault {
	case "instant-post-status", "instant-invite-missing", "instant-invite-duplicate", "instant-invite-wrong-identity", "instant-invite-wrong-access", "instant-invite-invalid-status", "instant-invite-malformed":
		return true
	}
	return false
}

func (f *strictResourceSharingEnforcementFake) instantChangeOwnerBaseline(path string) {
	candidate := strings.TrimSuffix(path, "/") + "/baseline.ics"
	f.objects[candidate] = bytes.Replace(f.objects[candidate], []byte("Resource sharing instant"), []byte("Changed owner baseline"), 1)
}

func (f *strictResourceSharingEnforcementFake) serveInstantPost(w http.ResponseWriter, path string, body []byte) {
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	inputs := strictResourceSharingMutationInputs(root)
	if len(inputs) != 1 || inputs[0].href != strictResourceSharingEnforcementUserPath("bob") || inputs[0].access != "read-write" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	comment := strictXMLDescendant(root, davNamespace, "comment")
	f.fixtureToken = strictXMLText(comment)
	f.instantOwnerCalendar = path
	f.instantStage = 1
	f.postSeen = true
	status := "invite-accepted"
	if f.fault == "instant-invitation" || f.fault == "instant-noresponse" || f.fault == "instant-noresponse-read-denied" || f.fault == "instant-noresponse-write-denied" {
		status = "invite-noresponse"
	}
	if f.fault == "instant-invite-invalid-status" {
		status = "invite-declined"
	}
	href := strictResourceSharingEnforcementUserPath("bob")
	if f.fault == "instant-invite-wrong-identity" {
		href = strictResourceSharingEnforcementUserPath("alice")
	}
	access := "read-write"
	if f.fault == "instant-invite-wrong-access" {
		access = "read"
	}
	sharee := `<D:sharee><D:href>` + xmlEsc(href) + `</D:href><D:` + status + `/>`
	if f.fault == "instant-invite-malformed" {
		sharee += `<D:invite-accepted/>`
	}
	sharee += `<D:share-access><D:` + access + `/></D:share-access><D:prop><D:displayname>` + xmlEsc(f.fixtureToken) + `</D:displayname></D:prop><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment></D:sharee>`
	if f.fault != "instant-invite-missing" {
		f.invites[path] = `<D:invite xmlns:D="DAV:">` + sharee
		if f.fault == "instant-invite-duplicate" {
			f.invites[path] += sharee
		}
		f.invites[path] += `</D:invite>`
	}
	f.shareAccess[path] = `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`
	if f.fault == "instant-owner-baseline-change" {
		f.instantChangeOwnerBaseline(path)
	}
	if !f.instantInviteFault() && f.fault != "instant-invitation" && f.fault != "instant-no-mount" {
		f.instantCreateMount(path, "-mount")
		if f.fault == "instant-mount-ambiguous" {
			f.instantCreateMount(path, "-other")
		}
	}
	if f.fault == "instant-notification" {
		f.instantNotification(path, "bob")
	}
	if f.fault == "instant-owner-notification" {
		f.instantNotification(path, "alice")
	}
	if f.fault == "instant-post-status" {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictResourceSharingEnforcementFake) serveInstantGet(w http.ResponseWriter, path, user string) bool {
	if f.instantMount == "" || user != "bob" || !strings.HasPrefix(path, f.instantMount+"/") {
		return false
	}
	if f.fault == "instant-folded" && strings.HasSuffix(path, "/baseline.ics") || f.fault == "instant-folded" && f.instantWriteSeen && strings.HasSuffix(path, "/instant-write.ics") {
		content := bytes.Replace(f.objects[path], []byte("Resource sharing"), []byte("Resource\r\n  sharing"), 1)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
		return true
	}
	if strings.HasSuffix(path, "/baseline.ics") {
		switch f.fault {
		case "instant-read-denied", "instant-noresponse-read-denied":
			w.WriteHeader(http.StatusForbidden)
			return true
		case "instant-read-mismatch":
			content := bytes.Replace(f.objects[path], []byte("Resource sharing instant"), []byte("Changed instant read"), 1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return true
		}
	}
	if f.instantWriteSeen && strings.HasSuffix(path, "/instant-write.ics") {
		switch f.fault {
		case "instant-write-read-denied":
			w.WriteHeader(http.StatusForbidden)
			return true
		case "instant-write-mismatch":
			content := bytes.Replace(f.objects[path], []byte("Resource sharing instant write"), []byte("Changed instant write"), 1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return true
		}
	}
	return false
}

func (f *strictResourceSharingEnforcementFake) serveInstantPut(w http.ResponseWriter, path, user string) bool {
	if f.instantMount == "" || user != "bob" || !strings.HasPrefix(path, f.instantMount+"/") || !strings.HasSuffix(path, "/instant-write.ics") {
		return false
	}
	f.instantWriteSeen = true
	switch f.fault {
	case "instant-write-denied", "instant-noresponse-write-denied":
		w.WriteHeader(http.StatusForbidden)
		return true
	case "instant-write-status":
		w.WriteHeader(http.StatusAccepted)
		return true
	}
	return false
}
