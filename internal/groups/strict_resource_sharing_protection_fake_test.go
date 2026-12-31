package groups

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
)

type strictResourceSharingProtectionRequest struct {
	path        string
	local       string
	action      string
	contentType string
	body        []byte
}

type strictResourceSharingProtectionFakeState struct {
	requests  []strictResourceSharingProtectionRequest
	mutations map[string]map[string]string
}

func newStrictResourceSharingProtectionFake(fault string) *strictResourceSharingEnforcementFake {
	fake := newStrictResourceSharingAccessFake(fault)
	fake.protection = &strictResourceSharingProtectionFakeState{mutations: map[string]map[string]string{}}
	return fake
}

func (f *strictResourceSharingProtectionFakeState) calendar(parent *strictResourceSharingEnforcementFake, path string) *strictResourceSharingAccessCalendar {
	if parent.access == nil {
		return nil
	}
	calendar := parent.access.calendarForPath(path)
	if calendar == nil || path != calendar.owner && path != calendar.mount {
		return nil
	}
	return calendar
}

func (f *strictResourceSharingProtectionFakeState) resourceProperty(parent *strictResourceSharingEnforcementFake, path, local string) (string, int, bool) {
	calendar := f.calendar(parent, path)
	if calendar == nil {
		return "", 0, false
	}
	if local != "share-access" && local != "invite" && local != "share-resource-uri" {
		return "", 0, false
	}
	if value := f.mutations[path][local]; value != "" {
		return value, http.StatusOK, true
	}
	switch local {
	case "share-access":
		access := "shared-owner"
		if path == calendar.mount {
			access = calendar.access
		}
		return `<D:share-access xmlns:D="DAV:"><D:` + access + `/></D:share-access>`, http.StatusOK, true
	case "invite":
		if path == calendar.owner {
			return parent.access.inviteProperty(calendar), http.StatusOK, true
		}
		return `<D:invite xmlns:D="DAV:"/>`, http.StatusOK, true
	case "share-resource-uri":
		if parent.fault == "protection-uri-absent" {
			return `<D:share-resource-uri xmlns:D="DAV:"/>`, http.StatusNotFound, true
		}
		return `<D:share-resource-uri xmlns:D="DAV:"><D:href>` + xmlEsc(calendar.owner) + `</D:href></D:share-resource-uri>`, http.StatusOK, true
	}
	return "", 0, false
}

func (f *strictResourceSharingProtectionFakeState) serveAllprop(w http.ResponseWriter, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	if !strings.Contains(string(body), "allprop") {
		return false
	}
	calendar := f.calendar(parent, path)
	if calendar == nil {
		return false
	}
	strictResourceSharingEnforcementStart(w)
	strictResourceSharingEnforcementResponseStart(w, path)
	strictResourceSharingEnforcementPropstat(w, http.StatusOK, `<D:resourcetype xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav"><D:collection/><C:calendar/></D:resourcetype>`)
	strictResourceSharingEnforcementPropstat(w, http.StatusOK, `<D:displayname xmlns:D="DAV:">`+xmlEsc(calendar.display[path])+`</D:displayname>`)
	if parent.fault == "protection-allprop-includes" {
		for _, local := range []string{"share-access", "invite", "share-resource-uri"} {
			property, code, _ := f.resourceProperty(parent, path, local)
			strictResourceSharingEnforcementPropstat(w, code, property)
		}
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	return true
}

func (f *strictResourceSharingProtectionFakeState) mutate(parent *strictResourceSharingEnforcementFake, calendar *strictResourceSharingAccessCalendar) {
	set := func(path, local, value string) {
		if f.mutations[path] == nil {
			f.mutations[path] = map[string]string{}
		}
		f.mutations[path][local] = value
	}
	switch parent.fault {
	case "protection-mutate-target":
		set(calendar.owner, "share-access", `<D:share-access xmlns:D="DAV:"><D:read/></D:share-access>`)
	case "protection-mutate-other":
		set(calendar.mount, "share-access", `<D:share-access xmlns:D="DAV:"><D:not-shared/></D:share-access>`)
	case "protection-mutate-displayname":
		set(calendar.owner, "invite", parent.access.inviteProperty(calendar))
		calendar.display[calendar.owner] = "Changed protection displayname"
	case "protection-mutate-content":
		object := calendar.owner + "/baseline.ics"
		parent.objects[object] = bytes.Replace(parent.objects[object], []byte("Resource sharing protection"), []byte("Changed protection content"), 1)
	}
}

func strictResourceSharingProtectionFakePropstat(w http.ResponseWriter, code int, property string, protectedError bool) {
	_, _ = fmt.Fprintf(w, `<D:propstat><D:prop>%s</D:prop><D:status>HTTP/1.1 %d Status</D:status>`, property, code)
	if protectedError {
		_, _ = fmt.Fprint(w, `<D:error><D:cannot-modify-protected-property/></D:error>`)
	}
	_, _ = fmt.Fprint(w, `</D:propstat>`)
}

func (f *strictResourceSharingProtectionFakeState) serveProppatch(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	calendar := f.calendar(parent, path)
	if calendar == nil {
		return false
	}
	root, err := strictParseXML(body)
	action := "set"
	container := strictXMLFirst(root, davNamespace, "set")
	if container == nil {
		action = "remove"
		container = strictXMLFirst(root, davNamespace, "remove")
	}
	prop := strictXMLFirst(container, davNamespace, "prop")
	if err != nil || prop == nil || len(prop.Children) != 1 {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	node := prop.Children[0]
	if node.Name.Space != davNamespace || node.Name.Local != "share-access" && node.Name.Local != "invite" && node.Name.Local != "share-resource-uri" {
		return false
	}
	requested, _ := strictPrivateEventsPublicRenderXML(node)
	f.requests = append(f.requests, strictResourceSharingProtectionRequest{path: path, local: node.Name.Local, action: action, contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), body...)})
	f.mutate(parent, calendar)
	switch parent.fault {
	case "protection-high-level-success":
		w.WriteHeader(http.StatusOK)
		return true
	case "protection-high-level-server":
		w.WriteHeader(http.StatusInternalServerError)
		return true
	case "protection-high-level", "protection-high-level-no-error":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		if parent.fault == "protection-high-level" {
			_, _ = fmt.Fprint(w, `<D:error xmlns:D="DAV:"><D:cannot-modify-protected-property/></D:error>`)
		}
		return true
	case "protection-malformed-multistatus":
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = fmt.Fprint(w, `<D:multistatus`)
		return true
	}
	strictResourceSharingEnforcementStart(w)
	strictResourceSharingEnforcementResponseStart(w, path)
	code := http.StatusForbidden
	protectedError := true
	property := requested
	switch parent.fault {
	case "protection-alternate-propstat":
		code = http.StatusConflict
		protectedError = false
	case "protection-no-error-element":
		protectedError = false
	case "protection-missing-propstat":
		property = `<D:displayname xmlns:D="DAV:"/>`
		protectedError = false
	case "protection-successful-propstat":
		code = http.StatusOK
		protectedError = false
	case "protection-server-propstat":
		code = http.StatusInternalServerError
		protectedError = false
	}
	strictResourceSharingProtectionFakePropstat(w, code, property, protectedError)
	if parent.fault == "protection-extra-success" {
		strictResourceSharingProtectionFakePropstat(w, http.StatusOK, `<D:displayname xmlns:D="DAV:"/>`, false)
	}
	_, _ = fmt.Fprint(w, `</D:response></D:multistatus>`)
	return true
}
