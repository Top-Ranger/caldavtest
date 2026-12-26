package groups

import (
	"bytes"
	"net/http"
	"strings"
)

type strictResourceSharingDeletionRequest struct {
	profile string
	path    string
	depth   string
}

type strictResourceSharingDeletionFakeState struct {
	requests          []strictResourceSharingDeletionRequest
	mounts            map[string]*strictResourceSharingAccessCalendar
	seen              map[string]bool
	removeInvite      map[string]bool
	changedCollection string
	changedHref       string
	changedOriginal   strictResourceSharingEnforcementNotification
	addedCollection   string
	addedHref         string
	addedCalendar     string
}

func newStrictResourceSharingDeletionFake(fault string) *strictResourceSharingEnforcementFake {
	fake := newStrictResourceSharingAccessFake(fault)
	fake.deletion = &strictResourceSharingDeletionFakeState{
		mounts: map[string]*strictResourceSharingAccessCalendar{}, seen: map[string]bool{}, removeInvite: map[string]bool{},
	}
	return fake
}

func (f *strictResourceSharingDeletionFakeState) resourceProperty(parent *strictResourceSharingEnforcementFake, path, local string) (string, int, bool) {
	if local != "invite" {
		return "", 0, false
	}
	calendar := parent.access.calendarForPath(path)
	if calendar == nil {
		for _, candidate := range f.mounts {
			if path == candidate.owner {
				calendar = candidate
				break
			}
		}
	}
	if calendar == nil || path != calendar.owner || !f.removeInvite[calendar.owner] {
		return "", 0, false
	}
	return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK, true
}

func (f *strictResourceSharingDeletionFakeState) removeMount(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar, path string) {
	delete(parent.calendars, path)
	delete(parent.acls, path)
	delete(parent.access.mounts, path)
	delete(parent.access.hiddenCalendars, path)
	calendar.mount = ""
	for candidate := range parent.objects {
		if strings.HasPrefix(candidate, strings.TrimSuffix(path, "/")+"/") {
			delete(parent.objects, candidate)
		}
	}
}

func (f *strictResourceSharingDeletionFakeState) hideMount(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar, path string) {
	parent.access.hiddenCalendars[path] = true
	delete(parent.calendars, path)
	delete(parent.acls, path)
	for candidate := range parent.objects {
		if strings.HasPrefix(candidate, strings.TrimSuffix(path, "/")+"/") {
			delete(parent.objects, candidate)
		}
	}
}

func (f *strictResourceSharingDeletionFakeState) emitNotification(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar, malformed bool) {
	collection := strictResourceSharingEnforcementNotifications("bob")
	href := collection + "/" + strictResourceSharingAccessNamespace(calendar.owner) + "-strict-resource-sharing-deletion-notification.xml"
	body := `<D:notification xmlns:D="DAV:"><D:dtstamp>2026-10-10T00:00:00Z</D:dtstamp><D:share-invite-notification><D:principal><D:href>/principals/alice/</D:href></D:principal><D:` + calendar.status + `/><D:sharer-resource-uri><D:href>` + xmlEsc(calendar.owner) + `</D:href></D:sharer-resource-uri><D:share-access><D:` + calendar.access + `/></D:share-access><D:comment>` + xmlEsc(calendar.token) + `</D:comment></D:share-invite-notification></D:notification>`
	if malformed {
		href = strings.TrimSuffix(href, ".xml") + "-malformed.xml"
		body = `<D:notification xmlns:D="DAV:"><D:comment>` + xmlEsc(calendar.owner) + `</D:comment>`
	}
	parent.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: body, property: `<CS:notificationtype xmlns:CS="` + csNS + `" xmlns:D="DAV:"><D:share-invite-notification/></CS:notificationtype>`}
}

func (f *strictResourceSharingDeletionFakeState) restore(parent *strictResourceSharingEnforcementFake) {
	if f.changedHref != "" {
		parent.notificationsByUser[f.changedCollection][f.changedHref] = f.changedOriginal
		f.changedCollection = ""
		f.changedHref = ""
	}
	if f.addedHref != "" {
		delete(parent.notificationsByUser[f.addedCollection], f.addedHref)
		f.addedCollection = ""
		f.addedHref = ""
	}
	if f.addedCalendar != "" {
		delete(parent.calendars, f.addedCalendar)
		delete(parent.acls, f.addedCalendar)
		f.addedCalendar = ""
	}
}

func (f *strictResourceSharingDeletionFakeState) applyFirst(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar, path string) {
	fault := parent.fault
	if fault == "deletion-mount-remains" {
		return
	}
	if fault == "deletion-hidden" {
		f.hideMount(parent, calendar, path)
		calendar.status = "invite-declined"
		return
	}
	f.removeMount(parent, calendar, path)
	calendar.status = "invite-declined"
	switch fault {
	case "deletion-literal-noresponse":
		calendar.status = "invite-noresponse"
	case "deletion-literal-invalid":
		calendar.status = "invite-invalid"
	case "deletion-status-retained":
		calendar.status = "invite-accepted"
	case "deletion-sharee-removed":
		f.removeInvite[calendar.owner] = true
	case "deletion-access-changed":
		if calendar.access == "read" {
			calendar.access = "read-write"
		} else {
			calendar.access = "read"
		}
	case "deletion-status-unknown":
		calendar.status = "invite-unknown"
	case "deletion-owner-object-changed":
		object := calendar.owner + "/baseline.ics"
		parent.objects[object] = bytes.Replace(parent.objects[object], []byte("Resource sharing deletion"), []byte("Changed deletion owner"), 1)
	case "deletion-owner-collection-removed":
		delete(parent.calendars, calendar.owner)
		delete(parent.acls, calendar.owner)
	case "deletion-second-home-residual":
		extra := "/calendars/bob/" + strictResourceSharingAccessNamespace(calendar.owner) + "-strict-resource-sharing-deletion-residual"
		parent.calendars[extra] = "bob"
		parent.acls[extra] = strictResourceSharingEnforcementACL("bob")
		f.addedCalendar = extra
	case "deletion-unrelated-notification":
		collection := strictResourceSharingEnforcementNotifications("alice")
		href := collection + "/existing.xml"
		original := parent.notificationsByUser[collection][href]
		f.changedCollection = collection
		f.changedHref = href
		f.changedOriginal = original
		changed := original
		changed.body = strings.Replace(changed.body, "Existing alice", "Changed by mount deletion", 1)
		parent.notificationsByUser[collection][href] = changed
	case "deletion-unexpected-notification":
		collection := strictResourceSharingEnforcementNotifications("bob")
		href := collection + "/unrelated-deletion.xml"
		parent.notificationsByUser[collection][href] = strictResourceSharingEnforcementNotification{body: `<D:notification xmlns:D="DAV:"><D:comment>Unrelated deletion notification</D:comment></D:notification>`, property: `<CS:notificationtype xmlns:CS="` + csNS + `"/>`}
		f.addedCollection = collection
		f.addedHref = href
	case "deletion-notification-malformed":
		f.emitNotification(parent, calendar, true)
		f.addedCollection = strictResourceSharingEnforcementNotifications("bob")
		f.addedHref = f.addedCollection + "/" + strictResourceSharingAccessNamespace(calendar.owner) + "-strict-resource-sharing-deletion-notification-malformed.xml"
	case "deletion-notification-emitted":
		f.emitNotification(parent, calendar, false)
	case "deletion-semantic-rewrite":
		object := calendar.owner + "/baseline.ics"
		parent.objects[object] = bytes.Replace(parent.objects[object], []byte("Resource sharing deletion"), []byte("Resource sharing\r\n  deletion"), 1)
	}
}

func (f *strictResourceSharingDeletionFakeState) serveDelete(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string) bool {
	calendar := f.mounts[path]
	if calendar == nil {
		calendar = parent.access.calendarForPath(path)
		if calendar == nil || path != calendar.mount {
			return false
		}
		f.mounts[path] = calendar
	}
	first := !f.seen[calendar.owner]
	f.requests = append(f.requests, strictResourceSharingDeletionRequest{profile: calendar.profile, path: path, depth: r.Header.Get("Depth")})
	if !first {
		f.restore(parent)
		f.removeMount(parent, calendar, path)
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	f.seen[calendar.owner] = true
	if parent.fault == "deletion-readonly-refused" && calendar.access == "read" || parent.fault == "deletion-refused" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if parent.fault == "deletion-status-500" {
		w.WriteHeader(http.StatusInternalServerError)
		return true
	}
	f.applyFirst(parent, calendar, path)
	status := http.StatusNoContent
	switch parent.fault {
	case "deletion-status-200":
		status = http.StatusOK
	case "deletion-status-202":
		status = http.StatusAccepted
	}
	w.WriteHeader(status)
	return true
}
