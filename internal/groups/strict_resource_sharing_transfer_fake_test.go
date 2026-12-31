package groups

import (
	"bytes"
	"net/http"
	"strings"
)

type strictResourceSharingTransferRequest struct {
	method            string
	source            string
	destination       string
	destinationHeader string
	overwrite         string
	depth             string
}

type strictResourceSharingTransferFakeProperties struct {
	access      string
	accessFound bool
	invite      string
	inviteFound bool
	uri         string
	uriFound    bool
}

type strictResourceSharingTransferFakeState struct {
	uris       map[*strictResourceSharingAccessCalendar]string
	copies     map[string]strictResourceSharingTransferFakeProperties
	moves      map[string]strictResourceSharingTransferFakeProperties
	requests   []strictResourceSharingTransferRequest
	copySeen   bool
	copySource string
	moveSeen   bool
	moveSource string
}

func newStrictResourceSharingTransferFake(fault string) *strictResourceSharingEnforcementFake {
	fake := newStrictResourceSharingAccessFake(fault)
	fake.transfer = &strictResourceSharingTransferFakeState{
		uris:   map[*strictResourceSharingAccessCalendar]string{},
		copies: map[string]strictResourceSharingTransferFakeProperties{}, moves: map[string]strictResourceSharingTransferFakeProperties{},
	}
	return fake
}

func (f *strictResourceSharingTransferFakeState) invitationURI(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) string {
	if parent.fault == "transfer-uri-urn" {
		return "urn:uuid:" + strictResourceSharingAccessNamespace(calendar.owner)
	}
	return calendar.owner
}

func (f *strictResourceSharingTransferFakeState) stableURI(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) string {
	if parent.fault == "transfer-uri-wrong" {
		return "/calendars/alice/original"
	}
	if parent.fault == "transfer-uri-unstable" && (f.copySeen || f.moveSeen) {
		return "urn:uuid:unstable-after-transfer"
	}
	if value := f.uris[calendar]; value != "" {
		return value
	}
	value := f.invitationURI(parent, calendar)
	f.uris[calendar] = value
	return value
}

func (f *strictResourceSharingTransferFakeState) sourceProperties(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar, path string) strictResourceSharingTransferFakeProperties {
	access := calendar.access
	if path == calendar.owner {
		access = "shared-owner"
	}
	invite := `<D:sharee><D:href>/principals/bob/</D:href><D:` + calendar.status + `/><D:share-access><D:` + calendar.access + `/></D:share-access><D:prop><D:displayname>` + xmlEsc(calendar.token) + `</D:displayname></D:prop><D:comment>` + xmlEsc(calendar.token) + `</D:comment></D:sharee>`
	inviteFound := true
	if path == calendar.mount && parent.fault == "transfer-mount-invite-empty" {
		invite = ""
	}
	uriFound := parent.fault != "transfer-uri-absent"
	return strictResourceSharingTransferFakeProperties{
		access: access, accessFound: true, invite: invite, inviteFound: inviteFound,
		uri: f.stableURI(parent, calendar), uriFound: uriFound,
	}
}

func (f *strictResourceSharingTransferFakeState) properties(parent *strictResourceSharingEnforcementFake, path string) (strictResourceSharingTransferFakeProperties, bool) {
	if properties, ok := f.copies[path]; ok {
		return properties, true
	}
	if properties, ok := f.moves[path]; ok {
		return properties, true
	}
	calendar := parent.access.calendarForPath(path)
	if calendar == nil || path != calendar.owner && path != calendar.mount {
		return strictResourceSharingTransferFakeProperties{}, false
	}
	properties := f.sourceProperties(parent, calendar, path)
	if parent.fault == "transfer-copy-source-mutated" && f.copySeen && path == f.copySource {
		properties.access = "not-shared"
	}
	if parent.fault == "transfer-other-instance-mutated" && f.moveSeen && path != f.moveSource {
		properties.access = "not-shared"
	}
	return properties, true
}

func (f *strictResourceSharingTransferFakeState) resourceProperty(parent *strictResourceSharingEnforcementFake, path, local string) (string, int, bool) {
	properties, ok := f.properties(parent, path)
	if !ok {
		return "", 0, false
	}
	switch local {
	case "share-access":
		if !properties.accessFound {
			return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound, true
		}
		return `<D:share-access xmlns:D="DAV:"><D:` + properties.access + `/></D:share-access>`, http.StatusOK, true
	case "invite":
		if !properties.inviteFound {
			return `<D:invite xmlns:D="DAV:"/>`, http.StatusNotFound, true
		}
		return `<D:invite xmlns:D="DAV:">` + properties.invite + `</D:invite>`, http.StatusOK, true
	case "share-resource-uri":
		if !properties.uriFound {
			return `<D:share-resource-uri xmlns:D="DAV:"/>`, http.StatusNotFound, true
		}
		if parent.fault == "transfer-uri-multiple" {
			return `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(properties.uri) + `</D:href><D:href>` + xmlEsc(properties.uri) + `</D:href></D:share-resource-uri>`, http.StatusOK, true
		}
		return `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(properties.uri) + `</D:href></D:share-resource-uri>`, http.StatusOK, true
	}
	return "", 0, false
}

func (f *strictResourceSharingTransferFakeState) moveRoot(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar, source, destination string) {
	if source == calendar.owner {
		delete(parent.access.calendars, source)
		parent.access.calendars[destination] = calendar
		calendar.owner = destination
		if calendar.mount != "" {
			parent.access.mounts[calendar.mount] = destination
		}
	} else if source == calendar.mount {
		delete(parent.access.mounts, source)
		parent.access.mounts[destination] = calendar.owner
		calendar.mount = destination
	}
	if value, ok := calendar.display[source]; ok {
		delete(calendar.display, source)
		calendar.display[destination] = value
	}
	if value, ok := calendar.dead[source]; ok {
		delete(calendar.dead, source)
		calendar.dead[destination] = value
	}
	delete(parent.calendars, source)
	delete(parent.acls, source)
	delete(parent.invites, source)
	delete(parent.shareAccess, source)
	delete(parent.shareResourceURI, source)
	for path := range parent.objects {
		if strings.HasPrefix(path, strings.TrimSuffix(source, "/")+"/") {
			delete(parent.objects, path)
		}
	}
}

func (f *strictResourceSharingTransferFakeState) serveTransfer(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, source string) bool {
	calendar := parent.access.calendarForPath(source)
	if calendar == nil || source != calendar.owner && source != calendar.mount {
		return false
	}
	destination, ok := strictSharingFakeTransferDestination(r)
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	f.requests = append(f.requests, strictResourceSharingTransferRequest{method: r.Method, source: source, destination: destination, destinationHeader: r.Header.Get("Destination"), overwrite: r.Header.Get("Overwrite"), depth: r.Header.Get("Depth")})
	if parent.fault == "transfer-copy-refused" && r.Method == "COPY" || parent.fault == "transfer-move-refused" && r.Method == "MOVE" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	if parent.calendars[destination] != "" || parent.objects[destination] != nil {
		w.WriteHeader(http.StatusConflict)
		return true
	}
	sourceProperties, _ := f.properties(parent, source)
	parent.calendars[destination] = parent.calendars[source]
	parent.acls[destination] = parent.acls[source]
	for path, content := range parent.objects {
		if strings.HasPrefix(path, strings.TrimSuffix(source, "/")+"/") {
			parent.objects[destination+strings.TrimPrefix(path, source)] = append([]byte(nil), content...)
		}
	}
	properties := sourceProperties
	if r.Method == "COPY" {
		properties.access = "not-shared"
		properties.accessFound = true
		properties.invite = ""
		properties.inviteFound = false
		switch parent.fault {
		case "transfer-copy-preserves-access":
			properties.access = sourceProperties.access
			properties.accessFound = sourceProperties.accessFound
		case "transfer-copy-preserves-invite":
			properties.invite = sourceProperties.invite
			properties.inviteFound = sourceProperties.inviteFound
		case "transfer-copy-drops-uri":
			properties.uriFound = false
		}
		f.copies[destination] = properties
		f.copySeen = true
		f.copySource = source
	} else {
		switch parent.fault {
		case "transfer-move-drops-access":
			properties.access = "not-shared"
		case "transfer-move-drops-invite":
			properties.invite = ""
			properties.inviteFound = false
		case "transfer-move-drops-uri":
			properties.uriFound = false
		}
		f.moves[destination] = properties
		f.moveSeen = true
		f.moveSource = source
		if parent.fault != "transfer-move-source-remains" {
			f.moveRoot(parent, calendar, source, destination)
		}
	}
	baseline := destination + "/baseline.ics"
	if parent.fault == "transfer-copy-content-mismatch" && r.Method == "COPY" || parent.fault == "transfer-move-content-mismatch" && r.Method == "MOVE" {
		parent.objects[baseline] = bytes.Replace(parent.objects[baseline], []byte("Resource sharing role"), []byte("Changed transfer content"), 1)
	}
	if parent.fault == "transfer-semantic-rewrite" {
		parent.objects[baseline] = bytes.Replace(parent.objects[baseline], []byte("Resource sharing role"), []byte("Resource sharing\r\n  role"), 1)
	}
	if parent.fault == "transfer-status-204" {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	return true
}
