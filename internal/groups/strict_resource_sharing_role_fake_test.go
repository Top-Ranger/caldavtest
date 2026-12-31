package groups

import (
	"bytes"
	"net/http"
	"strings"
)

type strictResourceSharingRoleRequest struct {
	method      string
	path        string
	contentType string
	body        []byte
}

type strictResourceSharingRoleFakeState struct {
	direct   map[string]map[string]string
	requests []strictResourceSharingRoleRequest
}

func newStrictResourceSharingRoleFake(fault string) *strictResourceSharingEnforcementFake {
	fake := newStrictResourceSharingAccessFake(fault)
	fake.role = &strictResourceSharingRoleFakeState{direct: map[string]map[string]string{}}
	return fake
}

func (f *strictResourceSharingRoleFakeState) root(parent *strictResourceSharingEnforcementFake, path string) (*strictResourceSharingAccessCalendar, string, bool) {
	if parent.access == nil {
		return nil, "", false
	}
	calendar := parent.access.calendarForPath(path)
	if calendar == nil {
		return nil, "", false
	}
	if path == calendar.owner || strings.HasPrefix(path, strings.TrimSuffix(calendar.owner, "/")+"/") {
		return calendar, calendar.owner, true
	}
	if calendar.mount != "" && (path == calendar.mount || strings.HasPrefix(path, strings.TrimSuffix(calendar.mount, "/")+"/")) {
		return calendar, calendar.mount, true
	}
	return nil, "", false
}

func (f *strictResourceSharingRoleFakeState) access(parent *strictResourceSharingEnforcementFake, root, user string) string {
	if parent.calendars[root] == user {
		return "all"
	}
	return f.direct[root][user]
}

func (f *strictResourceSharingRoleFakeState) record(r *http.Request, body []byte) {
	f.requests = append(f.requests, strictResourceSharingRoleRequest{method: r.Method, path: r.URL.RequestURI(), contentType: r.Header.Get("Content-Type"), body: append([]byte(nil), body...)})
}

func strictResourceSharingRolePrivileges(access string) string {
	switch access {
	case "all":
		return `<D:privilege><D:all/></D:privilege><D:privilege><D:share/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>`
	case "read-write":
		return `<D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege><D:privilege><D:write-content/></D:privilege><D:privilege><D:bind/></D:privilege><D:privilege><D:unbind/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>`
	case "read":
		return `<D:privilege><D:read/></D:privilege><D:privilege><D:read-current-user-privilege-set/></D:privilege>`
	default:
		return ""
	}
}

func (f *strictResourceSharingRoleFakeState) resourceProperty(parent *strictResourceSharingEnforcementFake, user, path, local string) (string, int, bool) {
	calendar, root, ok := f.root(parent, path)
	if !ok || path != calendar.owner && path != calendar.mount {
		return "", 0, false
	}
	if local == "current-user-privilege-set" {
		if parent.fault == "role-current-omitted" {
			return `<D:current-user-privilege-set xmlns:D="DAV:"/>`, http.StatusNotFound, true
		}
		access := f.access(parent, root, user)
		return `<D:current-user-privilege-set xmlns:D="DAV:">` + strictResourceSharingRolePrivileges(access) + `</D:current-user-privilege-set>`, http.StatusOK, true
	}
	if local != "share-access" {
		return "", 0, false
	}
	access := calendar.access
	if root == calendar.owner {
		access = "shared-owner"
	}
	switch parent.fault {
	case "role-share-access-missing":
		return `<D:share-access xmlns:D="DAV:"/>`, http.StatusNotFound, true
	case "role-mount-shared-owner":
		if root == calendar.mount && user == "alice" {
			access = "shared-owner"
		}
	case "role-mount-wrong-access":
		if root == calendar.mount {
			access = "read"
			if calendar.access == "read" {
				access = "read-write"
			}
		}
	case "role-owner-read-bob":
		if root == calendar.owner && user == "bob" {
			access = calendar.access
		}
	case "role-owner-read-alice":
		if root == calendar.owner && user == "alice" {
			access = calendar.access
		}
	}
	return `<D:share-access xmlns:D="DAV:"><D:` + access + `/></D:share-access>`, http.StatusOK, true
}

func (f *strictResourceSharingRoleFakeState) serveACL(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path string, body []byte) bool {
	calendar, root, ok := f.root(parent, path)
	if !ok || path != root {
		return false
	}
	f.record(r, body)
	if parent.fault == "role-mount-acl-refused" && root == calendar.mount || parent.fault == "role-owner-acl-refused" && root == calendar.owner {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	acl, err := strictParseXML(body)
	if err != nil || acl.Name.Space != davNamespace || acl.Name.Local != "acl" {
		w.WriteHeader(http.StatusBadRequest)
		return true
	}
	owner := parent.calendars[root]
	ownerHref := strictResourceSharingEnforcementUserPath(owner)
	for _, ace := range strictXMLChildren(acl, davNamespace, "ace") {
		principal := strictXMLFirst(ace, davNamespace, "principal")
		href := strictXMLText(strictXMLFirst(principal, davNamespace, "href"))
		if href == "" || href == ownerHref {
			continue
		}
		grantee := strings.TrimSuffix(strings.TrimPrefix(href, "/principals/"), "/")
		access := "read"
		grant := strictXMLFirst(ace, davNamespace, "grant")
		for _, privilege := range strictXMLChildren(grant, davNamespace, "privilege") {
			if strictXMLFirst(privilege, davNamespace, "all") != nil || strictXMLFirst(privilege, davNamespace, "write") != nil {
				access = "read-write"
			}
		}
		if f.direct[root] == nil {
			f.direct[root] = map[string]string{}
		}
		f.direct[root][grantee] = access
	}
	parent.acls[path] = acl
	if parent.fault == "role-acl-status-204" {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	return true
}

func (f *strictResourceSharingRoleFakeState) serveGet(w http.ResponseWriter, parent *strictResourceSharingEnforcementFake, path, user string) bool {
	calendar, root, ok := f.root(parent, path)
	if !ok {
		return false
	}
	if parent.fault == "role-cross-get-denied" && user != parent.calendars[root] || f.access(parent, root, user) == "" {
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	_ = calendar
	return false
}

func (f *strictResourceSharingRoleFakeState) servePut(w http.ResponseWriter, r *http.Request, parent *strictResourceSharingEnforcementFake, path, user string, body []byte) bool {
	name := path[strings.LastIndex(path, "/")+1:]
	if name != "owner-cross-write.ics" && name != "owner-instance-write.ics" {
		return false
	}
	calendar, root, ok := f.root(parent, path)
	if !ok {
		return false
	}
	f.record(r, body)
	access := f.access(parent, root, user)
	allowed := access == "all" || access == "read-write"
	if root == calendar.mount && calendar.access != "read-write" {
		allowed = false
	}
	switch parent.fault {
	case "role-mount-readonly-allowed":
		if root == calendar.mount {
			allowed = true
		}
	case "role-mount-readwrite-denied":
		if root == calendar.mount {
			allowed = false
		}
	case "role-owner-write-denied":
		if root == calendar.owner {
			allowed = false
		}
	}
	if !allowed {
		if parent.fault == "role-mount-readonly-hidden" && root == calendar.mount {
			parent.objects[path] = append([]byte(nil), body...)
		}
		w.WriteHeader(http.StatusForbidden)
		return true
	}
	ownerObject := calendar.owner + "/" + name
	mountObject := calendar.mount + "/" + name
	ownerBody := append([]byte(nil), body...)
	mountBody := append([]byte(nil), body...)
	switch parent.fault {
	case "role-mount-readwrite-owner-missing":
		if root == calendar.mount {
			parent.objects[mountObject] = mountBody
			w.WriteHeader(http.StatusCreated)
			return true
		}
	case "role-owner-write-mount-missing":
		if root == calendar.owner {
			parent.objects[ownerObject] = ownerBody
			w.WriteHeader(http.StatusCreated)
			return true
		}
	case "role-mount-write-mismatch":
		if root == calendar.mount {
			ownerBody = bytes.Replace(ownerBody, []byte("Resource sharing role write"), []byte("Changed owner role reflection"), 1)
		}
	case "role-owner-write-mismatch":
		if root == calendar.owner {
			mountBody = bytes.Replace(mountBody, []byte("Resource sharing role write"), []byte("Changed mount role reflection"), 1)
		}
	case "role-semantic-rewrite":
		ownerBody = bytes.Replace(ownerBody, []byte("Resource sharing role write"), []byte("Resource sharing role\r\n  write"), 1)
		mountBody = bytes.Replace(mountBody, []byte("Resource sharing role write"), []byte("Resource sharing role\r\n  write"), 1)
	}
	parent.objects[ownerObject] = ownerBody
	parent.objects[mountObject] = mountBody
	if parent.fault == "role-write-status-204" {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	return true
}
