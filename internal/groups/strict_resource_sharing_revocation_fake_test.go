package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

type strictResourceSharingRevocationRequest struct {
	method string
	user   string
	path   string
	depth  string
	body   []byte
}

type strictResourceSharingRevocationFakeState struct {
	requests          []strictResourceSharingRevocationRequest
	former            map[string]string
	transitions       map[string]string
	aliases           map[string][]string
	aliasCreated      map[string]bool
	mutated           bool
	deleteRefused     bool
	changedCollection string
	changedHref       string
	changedOriginal   strictResourceSharingEnforcementNotification
	addedCalendar     string
}

func newStrictResourceSharingRevocationFake(fault string) *strictResourceSharingEnforcementFake {
	fake := newStrictResourceSharingAccessFake(fault)
	fake.revocation = &strictResourceSharingRevocationFakeState{former: map[string]string{}, transitions: map[string]string{}, aliases: map[string][]string{}, aliasCreated: map[string]bool{}}
	return fake
}

func (f *strictResourceSharingRevocationFakeState) additionalOwner(path string) string {
	for owner, aliases := range f.aliases {
		for _, alias := range aliases {
			if path == alias || strings.HasPrefix(path, strings.TrimSuffix(alias, "/")+"/") {
				return owner
			}
		}
	}
	return ""
}

func (f *strictResourceSharingRevocationFakeState) calendar(parent *strictResourceSharingEnforcementFake, path string) (*strictResourceSharingAccessCalendar, bool) {
	if owner := f.additionalOwner(path); owner != "" {
		return parent.access.calendars[owner], true
	}
	if calendar := parent.access.calendarForPath(path); calendar != nil {
		viaMount := calendar.mount != "" && (path == calendar.mount || strings.HasPrefix(path, strings.TrimSuffix(calendar.mount, "/")+"/"))
		viaMount = viaMount || f.additionalOwner(path) == calendar.owner
		return calendar, viaMount
	}
	for mount, owner := range f.former {
		if path == mount || strings.HasPrefix(path, strings.TrimSuffix(mount, "/")+"/") {
			return parent.access.calendars[owner], true
		}
	}
	return nil, false
}

func (f *strictResourceSharingRevocationFakeState) afterMount(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) {
	if parent.fault != "revocation-additional-alias" && parent.fault != "revocation-alias-get-allowed" || f.aliasCreated[calendar.owner] {
		return
	}
	f.aliasCreated[calendar.owner] = true
	primary := calendar.mount
	secondary := primary + "-owner-alias"
	if strings.Contains(calendar.owner, "sharee-removal") {
		secondary = primary + "-sharee-alias"
	}
	f.aliases[calendar.owner] = append(f.aliases[calendar.owner], secondary)
	parent.calendars[secondary] = "bob"
	parent.acls[secondary] = strictResourceSharingEnforcementACL("bob")
	parent.access.mounts[secondary] = calendar.owner
	for path, content := range parent.objects {
		if strings.HasPrefix(path, strings.TrimSuffix(primary, "/")+"/") {
			parent.objects[secondary+strings.TrimPrefix(path, primary)] = append([]byte(nil), content...)
		}
	}
}

func (f *strictResourceSharingRevocationFakeState) record(r *http.Request, user, path string, body []byte) {
	f.requests = append(f.requests, strictResourceSharingRevocationRequest{method: r.Method, user: user, path: path, depth: r.Header.Get("Depth"), body: append([]byte(nil), body...)})
}

func (f *strictResourceSharingRevocationFakeState) resourceProperty(parent *strictResourceSharingEnforcementFake, path, local string) (string, int, bool) {
	if owner := f.additionalOwner(path); owner != "" {
		calendar := parent.access.calendars[owner]
		if calendar != nil && path != calendar.owner {
			switch local {
			case "share-access":
				return `<D:share-access xmlns:D="DAV:"><D:` + calendar.access + `/></D:share-access>`, http.StatusOK, true
			case "share-resource-uri":
				return `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(calendar.owner) + `</D:href></D:share-resource-uri>`, http.StatusOK, true
			}
		}
	}
	if local != "invite" || f.transitions[path] != "owner-revocation" || parent.fault == "revocation-invite-retained" {
		return "", 0, false
	}
	return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK, true
}

func (f *strictResourceSharingRevocationFakeState) removeMount(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) {
	mount := calendar.mount
	if mount == "" {
		return
	}
	f.former[mount] = calendar.owner
	delete(parent.calendars, mount)
	delete(parent.acls, mount)
	delete(parent.access.mounts, mount)
	delete(parent.access.hiddenCalendars, mount)
	calendar.mount = ""
	for path := range parent.objects {
		if strings.HasPrefix(path, strings.TrimSuffix(mount, "/")+"/") {
			delete(parent.objects, path)
		}
	}
}

func (f *strictResourceSharingRevocationFakeState) restore(parent *strictResourceSharingEnforcementFake) {
	if f.changedHref != "" {
		parent.notificationsByUser[f.changedCollection][f.changedHref] = f.changedOriginal
		f.changedCollection = ""
		f.changedHref = ""
	}
	if f.addedCalendar != "" {
		delete(parent.calendars, f.addedCalendar)
		delete(parent.acls, f.addedCalendar)
		for path := range parent.objects {
			if strings.HasPrefix(path, strings.TrimSuffix(f.addedCalendar, "/")+"/") {
				delete(parent.objects, path)
			}
		}
		f.addedCalendar = ""
	}
}

func (f *strictResourceSharingRevocationFakeState) semanticRewrite(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) {
	if parent.fault != "revocation-semantic-rewrite" {
		return
	}
	path := calendar.owner + "/baseline.ics"
	parent.objects[path] = bytes.Replace(parent.objects[path], []byte("Resource sharing revocation"), []byte("Resource sharing\r\n  revocation"), 1)
}

func (f *strictResourceSharingRevocationFakeState) applyMutation(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) {
	if f.mutated || calendar == nil {
		return
	}
	f.mutated = true
	switch parent.fault {
	case "revocation-owner-mutation":
		path := calendar.owner + "/baseline.ics"
		parent.objects[path] = bytes.Replace(parent.objects[path], []byte("Resource sharing revocation"), []byte("Changed after revocation"), 1)
	case "revocation-sharing-mutation":
		parent.acls[calendar.owner] = strictResourceSharingEnforcementACL("bob")
		calendar.access = "read"
		calendar.status = "invite-invalid"
	case "revocation-home-mutation":
		extra := "/calendars/alice/" + strictResourceSharingAccessNamespace(calendar.owner) + "-strict-resource-sharing-revocation-residual"
		parent.calendars[extra] = "alice"
		parent.acls[extra] = strictResourceSharingEnforcementACL("alice")
		f.addedCalendar = extra
	case "revocation-notification-mutation":
		collection := strictResourceSharingEnforcementNotifications("alice")
		href := collection + "/existing.xml"
		original := parent.notificationsByUser[collection][href]
		f.changedCollection = collection
		f.changedHref = href
		f.changedOriginal = original
		changed := original
		changed.body = strings.Replace(changed.body, "Existing alice", "Changed by denied request", 1)
		parent.notificationsByUser[collection][href] = changed
	}
}

func (f *strictResourceSharingRevocationFakeState) deny(w http.ResponseWriter, parent *strictResourceSharingEnforcementFake, path, privilege string, post bool) {
	fault := parent.fault
	if fault == "revocation-status-404" || !parent.aclFeature {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if post && fault == "revocation-status-500" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	body := `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>` + xmlEsc(path) + `</D:href><D:privilege><D:` + privilege + `/></D:privilege></D:resource></D:need-privileges></D:error>`
	if post {
		switch fault {
		case "revocation-denial-malformed":
			body = `<D:error xmlns:D="DAV:">`
		case "revocation-denial-root":
			body = `<D:wrong xmlns:D="DAV:"/>`
		case "revocation-denial-missing-need":
			body = `<D:error xmlns:D="DAV:"/>`
		case "revocation-denial-wrong-target":
			body = `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>/calendars/alice/other</D:href><D:privilege><D:` + privilege + `/></D:privilege></D:resource></D:need-privileges></D:error>`
		case "revocation-denial-wrong-privilege":
			wrong := "read"
			if privilege == "read" {
				wrong = "write-content"
			}
			body = `<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>` + xmlEsc(path) + `</D:href><D:privilege><D:` + wrong + `/></D:privilege></D:resource></D:need-privileges></D:error>`
		case "revocation-denial-leak":
			body = `<D:error xmlns:D="DAV:"><D:comment>BEGIN:VCALENDAR</D:comment></D:error>`
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = fmt.Fprint(w, body)
}

func (f *strictResourceSharingRevocationFakeState) allowGet(w http.ResponseWriter, parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar, path string) {
	content := parent.objects[path]
	if content == nil && calendar != nil {
		content = parent.objects[calendar.owner+"/baseline.ics"]
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(content)
}

func (f *strictResourceSharingRevocationFakeState) serveGet(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path, user string) bool {
	if user != "bob" || !strings.HasPrefix(path, "/calendars/") || !strings.Contains(path, "strict-resource-sharing-revocation-") {
		return false
	}
	f.record(r, user, path, nil)
	calendar, viaMount := f.calendar(parent, path)
	transition := ""
	if calendar != nil {
		transition = f.transitions[calendar.owner]
	}
	if transition == "sharee-removal" && parent.calendars[path] == "" {
		for mount := range f.former {
			if path == mount {
				w.WriteHeader(http.StatusNotFound)
				return true
			}
		}
	}
	if transition == "" && viaMount {
		return false
	}
	if transition == "" && !viaMount {
		if parent.fault == "revocation-direct-read" {
			return false
		}
		f.deny(w, parent, path, "read", false)
		return true
	}
	if parent.fault == "revocation-alias-get-allowed" && calendar != nil && f.additionalOwner(path) == calendar.owner {
		f.allowGet(w, parent, calendar, path)
		return true
	}
	if parent.fault == "revocation-get-allowed" {
		f.allowGet(w, parent, calendar, path)
		return true
	}
	f.applyMutation(parent, calendar)
	f.deny(w, parent, path, "read", true)
	return true
}

func (f *strictResourceSharingRevocationFakeState) servePut(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path, user string, body []byte) bool {
	if user != "bob" || !strings.HasPrefix(path, "/calendars/") || !strings.Contains(path, "strict-resource-sharing-revocation-") {
		return false
	}
	f.record(r, user, path, body)
	calendar, viaMount := f.calendar(parent, path)
	transition := ""
	if calendar != nil {
		transition = f.transitions[calendar.owner]
	}
	if transition == "" && viaMount {
		name := path[strings.LastIndex(path, "/")+1:]
		if name != "control.ics" && !strings.HasPrefix(name, "control-") {
			return false
		}
		if parent.fault == "revocation-control-refused" {
			f.deny(w, parent, path, "write-content", false)
			return true
		}
		parent.objects[path] = append([]byte(nil), body...)
		parent.objects[calendar.owner+"/"+name] = append([]byte(nil), body...)
		w.WriteHeader(http.StatusCreated)
		return true
	}
	if transition == "" && !viaMount {
		if parent.fault == "revocation-direct-write" {
			return false
		}
		f.deny(w, parent, path, "write-content", false)
		return true
	}
	if parent.fault == "revocation-put-allowed" {
		parent.objects[path] = append([]byte(nil), body...)
		if calendar != nil {
			parent.objects[calendar.owner+"/baseline.ics"] = append([]byte(nil), body...)
		}
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	f.applyMutation(parent, calendar)
	f.deny(w, parent, path, "write-content", true)
	return true
}

func (f *strictResourceSharingRevocationFakeState) servePost(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	if !strings.HasPrefix(path, "/calendars/") || !strings.Contains(path, "strict-resource-sharing-revocation-") {
		return false
	}
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != "share-resource" {
		return false
	}
	inputs := strictResourceSharingMutationInputs(root)
	if len(inputs) != 1 || inputs[0].access != "no-access" {
		return false
	}
	user, _, _ := r.BasicAuth()
	f.record(r, user, path, body)
	calendar := parent.access.calendars[path]
	if calendar == nil {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if parent.fault == "revocation-post-refused" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	f.transitions[path] = "owner-revocation"
	if parent.fault == "revocation-owner-mount-removed" {
		f.removeMount(parent, calendar)
	}
	f.semanticRewrite(parent, calendar)
	w.WriteHeader(http.StatusNoContent)
	return true
}

func (f *strictResourceSharingRevocationFakeState) serveDelete(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string) bool {
	if !strings.HasPrefix(path, "/calendars/") || !strings.Contains(path, "strict-resource-sharing-revocation-") {
		return false
	}
	user, _, _ := r.BasicAuth()
	calendar, viaMount := f.calendar(parent, path)
	if calendar != nil && path == calendar.owner {
		f.record(r, user, path, nil)
		f.restore(parent)
		return false
	}
	if user != "bob" || calendar == nil || !viaMount || path != calendar.mount || f.transitions[calendar.owner] != "" || !strings.Contains(calendar.owner, "sharee-removal") {
		return false
	}
	f.record(r, user, path, nil)
	if parent.fault == "revocation-delete-refused" && !f.deleteRefused {
		f.deleteRefused = true
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	f.former[path] = calendar.owner
	f.transitions[calendar.owner] = "sharee-removal"
	if parent.fault != "revocation-mount-remains" {
		f.removeMount(parent, calendar)
	}
	calendar.status = "invite-declined"
	switch parent.fault {
	case "revocation-status-retained":
		calendar.status = "invite-accepted"
	case "revocation-status-unknown":
		calendar.status = "invite-unknown"
	case "revocation-literal-noresponse":
		calendar.status = "invite-noresponse"
	}
	f.semanticRewrite(parent, calendar)
	status := http.StatusNoContent
	if parent.fault == "revocation-delete-status-200" {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	return true
}
