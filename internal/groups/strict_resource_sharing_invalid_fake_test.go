package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

type strictResourceSharingInvalidFakeEntry struct {
	href   string
	status string
	access string
}

func strictResourceSharingInvalidPath(path string) bool {
	return strings.Contains(path, "strict-resource-sharing-invalid")
}

func strictResourceSharingInvalidProfileName(path string) string {
	const marker = "strict-resource-sharing-invalid-"
	index := strings.Index(path, marker)
	if index < 0 {
		return ""
	}
	rest := path[index+len(marker):]
	if slash := strings.Index(rest, "/"); slash >= 0 {
		rest = rest[:slash]
	}
	return rest
}

func strictResourceSharingInvalidNamespace(path string) string {
	name := path[strings.LastIndex(path, "/")+1:]
	const marker = "strict-resource-sharing-invalid-"
	if index := strings.Index(name, marker); index > 0 {
		return strings.TrimSuffix(name[:index], "-")
	}
	return "caldavtest-invalid"
}

func (f *strictResourceSharingEnforcementFake) invalidInviteProperty(path string) (string, int) {
	if invite := f.invites[path]; invite != "" {
		return invite, http.StatusOK
	}
	if !f.invalidSeen[path] {
		switch f.fault {
		case "initial-invite-nonempty":
			return `<D:invite xmlns:D="DAV:"><D:sharee><D:href>/principals/bob/</D:href><D:invite-noresponse/><D:share-access><D:read/></D:share-access><D:prop/></D:sharee></D:invite>`, http.StatusOK
		case "invite-omitted":
			return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound
		}
	}
	return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK
}

func (f *strictResourceSharingEnforcementFake) invalidAccessProperty(path string) (string, int) {
	if access := f.shareAccess[path]; access != "" {
		return access, http.StatusOK
	}
	if !f.invalidSeen[path] {
		switch f.fault {
		case "explicit-not-shared":
			return `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`, http.StatusOK
		case "initial-access-shared-owner":
			return `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`, http.StatusOK
		}
	}
	return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound
}

func (f *strictResourceSharingEnforcementFake) invalidApply(path string, entries []strictResourceSharingInvalidFakeEntry) {
	var invite strings.Builder
	invite.WriteString(`<D:invite xmlns:D="DAV:">`)
	for _, entry := range entries {
		invite.WriteString(`<D:sharee><D:href>` + xmlEsc(entry.href) + `</D:href><D:` + entry.status + `/>`)
		invite.WriteString(`<D:share-access><D:` + entry.access + `/></D:share-access>`)
		invite.WriteString(`<D:prop><D:displayname>` + xmlEsc(f.fixtureToken) + `</D:displayname></D:prop><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment></D:sharee>`)
	}
	invite.WriteString(`</D:invite>`)
	f.invites[path] = invite.String()
	f.shareAccess[path] = `<D:share-access xmlns:D="DAV:"><D:shared-owner/></D:share-access>`
}

func (f *strictResourceSharingEnforcementFake) invalidCreateMount(path, user string) string {
	profile := strictResourceSharingInvalidProfileName(path)
	mount := fmt.Sprintf("/calendars/%s/%s-strict-resource-sharing-invalid-%s-mount", user, f.fixtureToken, profile)
	f.calendars[mount] = user
	f.acls[mount] = strictResourceSharingEnforcementACL(user)
	f.shareAccess[mount] = `<D:share-access xmlns:D="DAV:"><D:read-write/></D:share-access>`
	f.shareResourceURI[mount] = `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(path) + `</D:href></D:share-resource-uri>`
	objects := map[string][]byte{}
	for candidate, content := range f.objects {
		if strings.HasPrefix(candidate, path+"/") {
			objects[mount+strings.TrimPrefix(candidate, path)] = append([]byte(nil), content...)
		}
	}
	for candidate, content := range objects {
		f.objects[candidate] = content
	}
	return mount
}

func (f *strictResourceSharingEnforcementFake) invalidNotification(path, user string) {
	profile := strictResourceSharingInvalidProfileName(path)
	collection := strictResourceSharingEnforcementNotifications(user)
	resource := fmt.Sprintf("%s/%s-%s-%s.xml", collection, f.fixtureToken, profile, user)
	f.notificationsByUser[collection][resource] = strictResourceSharingEnforcementNotification{
		body:     `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-06-06T00:00:00Z</D:dtstamp><D:share-invite-notification><D:comment>` + xmlEsc(f.fixtureToken) + `</D:comment><D:sharer-resource-uri><D:href>` + xmlEsc(path) + `</D:href></D:sharer-resource-uri></D:share-invite-notification></D:notification>`,
		property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`,
	}
}

func (f *strictResourceSharingEnforcementFake) invalidDefaultStatus(profile string) int {
	if profile == "missing-media" || profile == "wrong-media" {
		return http.StatusUnsupportedMediaType
	}
	return http.StatusBadRequest
}

func (f *strictResourceSharingEnforcementFake) invalidEntry(user, status, access string) strictResourceSharingInvalidFakeEntry {
	return strictResourceSharingInvalidFakeEntry{href: strictResourceSharingEnforcementUserPath(user), status: status, access: access}
}

func (f *strictResourceSharingEnforcementFake) serveInvalidPost(w http.ResponseWriter, r *http.Request, path string, body []byte) {
	profile := strictResourceSharingInvalidProfileName(path)
	f.invalidSeen[path] = true
	f.invalidContentTypes[profile] = r.Header.Get("Content-Type")
	_, f.invalidPresent[profile] = r.Header[http.CanonicalHeaderKey("Content-Type")]
	f.fixtureToken = strictResourceSharingInvalidNamespace(path)
	root, err := strictParseXML(body)
	if err == nil {
		if comment := strictXMLDescendant(root, davNamespace, "comment"); comment != nil && strictXMLText(comment) != "" {
			f.fixtureToken = strictXMLText(comment)
		}
	}
	status := f.invalidDefaultStatus(profile)
	switch f.fault {
	case "invalid-accept-no-effect":
		status = http.StatusNoContent
	case "invalid-alternate-status":
		switch profile {
		case "missing-media":
			status = http.StatusForbidden
		case "wrong-media":
			status = http.StatusConflict
		case "wrong-root":
			status = http.StatusOK
		case "empty-share":
			status = http.StatusAccepted
		case "mixed":
			status = http.StatusOK
		default:
			status = http.StatusConflict
		}
	case "invalid-apply-valid", "invalid-apply-instant":
		if profile == "missing-media" || profile == "wrong-media" || profile == "mixed" {
			access := "read-write"
			if profile == "missing-media" {
				access = "read"
			}
			statusValue := "invite-noresponse"
			if f.fault == "invalid-apply-instant" {
				statusValue = "invite-accepted"
			}
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", statusValue, access)})
			if f.fault == "invalid-apply-instant" {
				f.invalidCreateMount(path, "bob")
			}
			status = http.StatusNoContent
		}
	case "invalid-invite-invalid":
		status = http.StatusNoContent
		switch profile {
		case "missing-media":
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-invalid", "read")})
		case "wrong-media":
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-invalid", "read-write")})
		case "wrong-root", "missing-access", "empty-access", "multiple-access", "unknown-access":
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-invalid", "no-access")})
		case "mixed":
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-invalid", "read-write"), f.invalidEntry("charlie", "invite-invalid", "no-access")})
		}
	case "invalid-notifications":
		f.invalidNotification(path, "bob")
		if profile == "wrong-media" {
			f.invalidNotification(path, "alice")
		}
		if profile == "mixed" {
			f.invalidNotification(path, "charlie")
		}
	}
	switch f.fault {
	case "invalid-malformed-access":
		if profile == "malformed-xml" {
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-noresponse", "read")})
			status = http.StatusNoContent
		}
	case "invalid-missing-access-grant":
		if profile == "missing-access" {
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-accepted", "read-write")})
			f.invalidCreateMount(path, "bob")
			status = http.StatusNoContent
		}
	case "invalid-unknown-access-grant":
		if profile == "unknown-access" {
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-noresponse", "read")})
			status = http.StatusNoContent
		}
	case "invalid-mixed-third-grant":
		if profile == "mixed" {
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-noresponse", "read-write"), f.invalidEntry("charlie", "invite-noresponse", "read")})
			status = http.StatusNoContent
		}
	case "invalid-mixed-valid-wrong-access":
		if profile == "mixed" {
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-noresponse", "read")})
			status = http.StatusNoContent
		}
	case "invalid-unrelated-third":
		if profile == "malformed-xml" {
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("charlie", "invite-noresponse", "read")})
			status = http.StatusNoContent
		}
	case "invalid-owner-object-change":
		if profile == "wrong-root" {
			candidate := path + "/baseline.ics"
			f.objects[candidate] = bytes.Replace(f.objects[candidate], []byte("Resource sharing invalid "+profile), []byte("Changed invalid owner"), 1)
		}
	case "invalid-owner-acl-change":
		if profile == "missing-access" {
			ace, parseErr := strictParseXML([]byte(`<D:ace xmlns:D="DAV:"><D:principal><D:href>/principals/bob/</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace>`))
			if parseErr == nil {
				f.acls[path].Children = append(f.acls[path].Children, ace)
			}
		}
	case "invalid-mount":
		if profile == "empty-access" {
			f.invalidCreateMount(path, "bob")
			status = http.StatusNoContent
		}
	case "invalid-malformed-invite":
		if profile == "missing-access" {
			f.invites[path] = `<D:invite xmlns:D="DAV:"><D:sharee>`
			status = http.StatusNoContent
		}
	case "invalid-valid-wrong-access":
		if profile == "wrong-media" {
			f.invalidApply(path, []strictResourceSharingInvalidFakeEntry{f.invalidEntry("bob", "invite-noresponse", "read")})
			status = http.StatusNoContent
		}
	}
	w.WriteHeader(status)
}

func (f *strictResourceSharingEnforcementFake) serveInvalidGet(w http.ResponseWriter, path, user string) bool {
	if !strictResourceSharingInvalidPath(path) || !strings.HasSuffix(path, "/baseline.ics") {
		return false
	}
	calendar := strings.TrimSuffix(path, "/baseline.ics")
	if user == "alice" {
		content, exists := f.objects[path]
		if f.fault == "invalid-folded" && exists {
			content = bytes.Replace(content, []byte("Resource sharing"), []byte("Resource\r\n  sharing"), 1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return true
		}
		return false
	}
	if f.fault == "invalid-preexisting-direct" {
		return false
	}
	if f.fault == "invalid-direct-access" && strictResourceSharingInvalidProfileName(calendar) == "missing-access" && f.invalidSeen[calendar] && user == "bob" {
		return false
	}
	w.WriteHeader(http.StatusForbidden)
	return true
}
