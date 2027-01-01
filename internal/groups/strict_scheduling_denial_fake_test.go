package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/harness"
)

type strictSchedulingDenialFakeACE struct {
	raw           *strictXMLNode
	principal     string
	all           bool
	authenticated bool
	owner         bool
	grant         bool
	privileges    []strictACEvaluationKey
	protected     bool
	inherited     bool
}

type strictSchedulingDenialFakeResource struct {
	path           string
	kind           string
	owner          string
	parent         string
	body           []byte
	aces           []strictSchedulingDenialFakeACE
	supported      *strictXMLNode
	supportedText  string
	aclText        string
	tree           *strictACEvaluationTree
	defaultPresent bool
	defaultHref    string
	components     map[string]bool
	transparent    bool
	created        bool
	current        map[string]map[strictACEvaluationKey]bool
}

type strictSchedulingDenialFakeRequest struct {
	method string
	path   string
	user   string
	body   string
}

type strictSchedulingDenialFake struct {
	mu                sync.Mutex
	t                 *testing.T
	resources         map[string]*strictSchedulingDenialFakeResource
	counters          map[string]int
	requests          []strictSchedulingDenialFakeRequest
	fault             string
	addAsRequest      bool
	transparent       bool
	fixtureComponents map[string]bool
	serial            int
	baselineACL       map[string]string
	baselineDefault   map[string]strictDefaultCalendarState
	baselineBodies    map[string][]byte
}

func strictSchedulingDenialFakePath(value string) string {
	return strictPrincipalMatchPath(strictDefaultCalendarRequestPath(value))
}

func strictSchedulingDenialFakeParent(value string) string {
	path := strictSchedulingDenialFakePath(value)
	if path == "/" {
		return ""
	}
	index := strings.LastIndex(path, "/")
	if index <= 0 {
		return "/"
	}
	return path[:index]
}

func strictSchedulingDenialFakeHref(resource *strictSchedulingDenialFakeResource) string {
	if resource.path == "/" {
		return "/"
	}
	if resource.kind != "object" {
		return resource.path + "/"
	}
	return resource.path
}

func strictSchedulingDenialFakeParseACE(raw *strictXMLNode) (strictSchedulingDenialFakeACE, error) {
	ace := strictSchedulingDenialFakeACE{raw: strictACEvaluationCopyXML(raw), grant: strictXMLFirst(raw, davNamespace, "grant") != nil, protected: strictXMLFirst(raw, davNamespace, "protected") != nil, inherited: strictXMLFirst(raw, davNamespace, "inherited") != nil}
	principal := strictXMLFirst(raw, davNamespace, "principal")
	if principal == nil || len(principal.Children) != 1 {
		return ace, fmt.Errorf("invalid ACE principal")
	}
	choice := principal.Children[0]
	switch choice.Name.Local {
	case "href":
		ace.principal = strictSchedulingDenialFakePath(strictXMLText(choice))
	case "all":
		ace.all = true
	case "authenticated":
		ace.authenticated = true
	case "property":
		ace.owner = strictXMLFirst(choice, davNamespace, "owner") != nil
	default:
		return ace, fmt.Errorf("unsupported ACE principal %s", choice.Name.Local)
	}
	clause := strictXMLFirst(raw, davNamespace, "deny")
	if ace.grant {
		clause = strictXMLFirst(raw, davNamespace, "grant")
	}
	if clause == nil {
		return ace, fmt.Errorf("ACE has no grant or deny")
	}
	for _, wrapper := range strictXMLChildren(clause, davNamespace, "privilege") {
		key, err := strictACEvaluationPrivilegeWrapper(wrapper)
		if err != nil {
			return ace, err
		}
		ace.privileges = append(ace.privileges, key)
	}
	return ace, nil
}

func strictSchedulingDenialFakeMakeACE(principal string, grant bool, protected bool, privileges ...strictACEvaluationKey) strictSchedulingDenialFakeACE {
	raw := strictACEvaluationMakeACE(principal, grant, privileges)
	if protected {
		raw.Children = append(raw.Children, &strictXMLNode{Name: strictSchedulingDenialFakeXMLName(davNamespace, "protected")})
	}
	ace, err := strictSchedulingDenialFakeParseACE(raw)
	if err != nil {
		panic(err)
	}
	return ace
}

func strictSchedulingDenialFakeXMLName(space, local string) xml.Name {
	return xml.Name{Space: space, Local: local}
}

func strictSchedulingDenialFakeFindPrivilege(node *strictXMLNode, wanted strictACEvaluationKey) *strictXMLNode {
	if node.Name.Space == davNamespace && node.Name.Local == "supported-privilege" {
		key, err := strictACEvaluationPrivilegeWrapper(strictXMLFirst(node, davNamespace, "privilege"))
		if err == nil && key == wanted {
			return node
		}
	}
	for _, child := range node.Children {
		if found := strictSchedulingDenialFakeFindPrivilege(child, wanted); found != nil {
			return found
		}
	}
	return nil
}

func strictSchedulingDenialFakeRemovePrivilege(node *strictXMLNode, wanted strictACEvaluationKey) bool {
	for index, child := range node.Children {
		if child.Name.Space == davNamespace && child.Name.Local == "supported-privilege" {
			key, err := strictACEvaluationPrivilegeWrapper(strictXMLFirst(child, davNamespace, "privilege"))
			if err == nil && key == wanted {
				node.Children = append(node.Children[:index], node.Children[index+1:]...)
				return true
			}
		}
		if strictSchedulingDenialFakeRemovePrivilege(child, wanted) {
			return true
		}
	}
	return false
}

func strictSchedulingDenialFakeSupported(t *testing.T, collection, path, fault string) (*strictXMLNode, *strictACEvaluationTree) {
	t.Helper()
	writeChildren := strictSchedulingDenialTestEntry(davNamespace, "bind") + strictSchedulingDenialTestEntry(davNamespace, "unbind") + strictSchedulingDenialTestEntry(davNamespace, "write-properties") + strictSchedulingDenialTestEntry(davNamespace, "write-content")
	write := strictSchedulingDenialTestEntry(davNamespace, "write", writeChildren)
	branches := ""
	for _, item := range []struct {
		collection string
		branch     string
		children   []string
	}{{"inbox", "schedule-deliver", []string{"schedule-deliver-invite", "schedule-deliver-reply", "schedule-query-freebusy"}}, {"outbox", "schedule-send", []string{"schedule-send-invite", "schedule-send-reply", "schedule-send-freebusy"}}} {
		if item.collection != collection {
			continue
		}
		children := ""
		for _, child := range item.children {
			children += strictSchedulingDenialTestEntry(caldavNamespace, child)
		}
		branches += strictSchedulingDenialTestEntry(caldavNamespace, item.branch, children)
	}
	all := strictSchedulingDenialTestEntry(davNamespace, "all", strictSchedulingDenialTestEntry(davNamespace, "read"), strictSchedulingDenialTestEntry(davNamespace, "read-current-user-privilege-set"), strictSchedulingDenialTestEntry(davNamespace, "read-acl"), strictSchedulingDenialTestEntry(davNamespace, "write-acl"), write, branches)
	text := `<D:supported-privilege-set xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + all + `</D:supported-privilege-set>`
	root, err := strictParseXML([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := strictACEvaluationParseTree(root)
	if err != nil {
		t.Fatal(err)
	}
	served := strictACEvaluationCopyXML(root)
	if fault == "abstract-deliver-invite" && path == "/inbox/alice" {
		node := strictSchedulingDenialFakeFindPrivilege(served, strictSchedulingDenialKey("schedule-deliver-invite"))
		node.Children = append([]*strictXMLNode{{Name: strictSchedulingDenialFakeXMLName(davNamespace, "abstract")}}, node.Children...)
	}
	if fault == "missing-send-reply" && path == "/outbox/alice" {
		strictSchedulingDenialFakeRemovePrivilege(served, strictSchedulingDenialKey("schedule-send-reply"))
	}
	return served, tree
}

func strictSchedulingDenialFakeMatch(ace strictSchedulingDenialFakeACE, resource *strictSchedulingDenialFakeResource, user string) bool {
	if ace.all || ace.authenticated {
		return true
	}
	if ace.owner {
		return resource.owner == user
	}
	return ace.principal != "" && ace.principal == strictSchedulingDenialFakePath("/principals/"+user)
}

func strictSchedulingDenialFakeExpanded(resource *strictSchedulingDenialFakeResource, ace strictSchedulingDenialFakeACE) map[strictACEvaluationKey]bool {
	values := map[strictACEvaluationKey]bool{}
	for _, privilege := range ace.privileges {
		if entry := resource.tree.nodes[privilege]; entry != nil {
			for key := range entry.closure {
				values[key] = true
			}
		}
	}
	return values
}

func strictSchedulingDenialFakeCurrent(resource *strictSchedulingDenialFakeResource, user string) map[strictACEvaluationKey]bool {
	if current := resource.current[user]; current != nil {
		return current
	}
	current := map[strictACEvaluationKey]bool{}
	for _, name := range resource.tree.order {
		entry := resource.tree.nodes[name]
		if entry.abstract {
			continue
		}
		granted := false
		for _, ace := range resource.aces {
			if !strictSchedulingDenialFakeMatch(ace, resource, user) {
				continue
			}
			expanded := strictSchedulingDenialFakeExpanded(resource, ace)
			if !expanded[name] {
				continue
			}
			if ace.grant {
				granted = true
				break
			}
			granted = false
			break
		}
		if granted {
			current[name] = true
		}
	}
	if resource.current == nil {
		resource.current = map[string]map[strictACEvaluationKey]bool{}
	}
	resource.current[user] = current
	return current
}

func strictSchedulingDenialFakeAllowed(resource *strictSchedulingDenialFakeResource, user string, aggregate, leaf strictACEvaluationKey) bool {
	current := strictSchedulingDenialFakeCurrent(resource, user)
	return current[aggregate] || current[leaf]
}

func strictSchedulingDenialFakeRender(node *strictXMLNode) string {
	text, err := strictPrivateEventsPublicRenderXML(node)
	if err != nil {
		panic(err)
	}
	return text
}

func strictSchedulingDenialFakeSupportedInner(resource *strictSchedulingDenialFakeResource) string {
	if resource.supportedText != "" {
		return resource.supportedText
	}
	var value strings.Builder
	for _, child := range resource.supported.Children {
		value.WriteString(strictSchedulingDenialFakeRender(child))
	}
	resource.supportedText = value.String()
	return resource.supportedText
}

func strictSchedulingDenialFakeACL(resource *strictSchedulingDenialFakeResource) string {
	if resource.aclText == "" {
		var value strings.Builder
		for _, ace := range resource.aces {
			value.WriteString(strictSchedulingDenialFakeRender(ace.raw))
		}
		resource.aclText = value.String()
	}
	return `<D:acl xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + resource.aclText + `</D:acl>`
}

func strictSchedulingDenialFakeBaselineACL(resource *strictSchedulingDenialFakeResource) string {
	var values []string
	for _, ace := range resource.aces {
		values = append(values, strictPrivateEventsPublicCanonical(ace.raw))
	}
	return strings.Join(values, "\n")
}

func newStrictSchedulingDenialFake(t *testing.T, fault string) *strictSchedulingDenialFake {
	fake := &strictSchedulingDenialFake{
		t:         t,
		resources: map[string]*strictSchedulingDenialFakeResource{}, counters: map[string]int{}, fault: fault,
		addAsRequest: fault == "add-as-request" || fault == "reduced-combined", transparent: fault == "transparent" || fault == "reduced-combined",
		baselineACL: map[string]string{}, baselineDefault: map[string]strictDefaultCalendarState{}, baselineBodies: map[string][]byte{},
	}
	if fault == "vtodo-missing" || fault == "reduced-combined" {
		fake.fixtureComponents = map[string]bool{"VEVENT": true, "VFREEBUSY": true}
	}
	add := func(path, kind, owner, parent string, body []byte) *strictSchedulingDenialFakeResource {
		path = strictSchedulingDenialFakePath(path)
		collection := ""
		if kind == "inbox" || kind == "outbox" {
			collection = kind
		}
		supported, tree := strictSchedulingDenialFakeSupported(t, collection, path, fault)
		resource := &strictSchedulingDenialFakeResource{path: path, kind: kind, owner: owner, parent: parent, body: body, supported: supported, tree: tree, components: map[string]bool{"VEVENT": true, "VTODO": true, "VFREEBUSY": true}, transparent: fake.transparent}
		other := "bob"
		if owner == "bob" {
			other = "alice"
		}
		resource.aces = append(resource.aces, strictSchedulingDenialFakeMakeACE("/principals/"+owner, true, true, strictSchedulingDenialDAVKey("all")))
		privileges := []strictACEvaluationKey{strictSchedulingDenialDAVKey("read"), strictSchedulingDenialDAVKey("read-current-user-privilege-set")}
		if kind == "inbox" {
			privileges = append(privileges, strictSchedulingDenialKey("schedule-deliver-reply"))
		}
		if kind == "outbox" {
			privileges = append(privileges, strictSchedulingDenialKey("schedule-send-reply"))
		}
		resource.aces = append(resource.aces, strictSchedulingDenialFakeMakeACE("/principals/"+other, true, false, privileges...))
		fake.resources[path] = resource
		return resource
	}
	add("/", "collection", "alice", "", nil)
	for _, user := range []string{"alice", "bob"} {
		add("/principals/"+user, "principal", user, "/principals", nil)
		add("/calendars/"+user, "home", user, "/calendars", nil)
		original := add("/calendars/"+user+"/original", "calendar", user, "/calendars/"+user, nil)
		original.defaultHref = ""
		add("/calendars/"+user+"/original/sentinel.ics", "object", user, original.path, []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:sentinel-"+user+"@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nSUMMARY:Sentinel\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"))
		inbox := add("/inbox/"+user, "inbox", user, "/inbox", nil)
		inbox.defaultPresent = true
		inbox.defaultHref = original.path
		add("/inbox/"+user+"/sentinel.ics", "object", user, inbox.path, []byte("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//caldavtest//EN\r\nBEGIN:VEVENT\r\nUID:inbox-sentinel-"+user+"@caldavtest.local\r\nDTSTAMP:20260101T000000Z\r\nDTSTART:20260202T090000Z\r\nDTEND:20260202T100000Z\r\nSUMMARY:Inbox sentinel\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"))
		add("/outbox/"+user, "outbox", user, "/outbox", nil)
	}
	for path, resource := range fake.resources {
		fake.baselineACL[path] = strictSchedulingDenialFakeBaselineACL(resource)
		fake.baselineBodies[path] = append([]byte(nil), resource.body...)
		if resource.kind == "inbox" {
			fake.baselineDefault[path] = strictDefaultCalendarState{Present: resource.defaultPresent, Href: resource.defaultHref}
		}
	}
	return fake
}

func strictSchedulingDenialFakeEscape(value string) string {
	var escaped strings.Builder
	_ = xml.EscapeText(&escaped, []byte(value))
	return escaped.String()
}

func strictSchedulingDenialFakeProperty(resource *strictSchedulingDenialFakeResource, user string, space, local string) (string, bool) {
	prefix := "D"
	if space == caldavNamespace {
		prefix = "C"
	}
	open := "<" + prefix + ":" + local
	close := "</" + prefix + ":" + local + ">"
	href := func(value string) string {
		return "<D:href>" + strictSchedulingDenialFakeEscape(value) + "</D:href>"
	}
	switch local {
	case "current-user-principal":
		return open + ">" + href("/principals/"+user+"/") + close, true
	case "resourcetype":
		value := open + ">"
		switch resource.kind {
		case "collection", "home", "calendar", "inbox", "outbox":
			value += "<D:collection/>"
		case "principal":
			value += "<D:principal/>"
		}
		if resource.kind == "calendar" {
			value += "<C:calendar/>"
		}
		if resource.kind == "inbox" {
			value += "<C:schedule-inbox/>"
		}
		if resource.kind == "outbox" {
			value += "<C:schedule-outbox/>"
		}
		return value + close, true
	case "principal-URL":
		return open + ">" + href("/principals/"+resource.owner+"/") + close, resource.kind == "principal"
	case "displayname":
		return open + ">" + strictSchedulingDenialFakeEscape(resource.path) + close, true
	case "group-membership", "acl-restrictions", "inherited-acl-set":
		return open + "/>", true
	case "calendar-user-address-set":
		return open + ">" + href("mailto:"+resource.owner+"@example.test") + close, resource.kind == "principal"
	case "calendar-home-set":
		return open + ">" + href("/calendars/"+resource.owner+"/") + close, resource.kind == "principal"
	case "schedule-inbox-URL":
		return open + ">" + href("/inbox/"+resource.owner+"/") + close, resource.kind == "principal"
	case "schedule-outbox-URL":
		return open + ">" + href("/outbox/"+resource.owner+"/") + close, resource.kind == "principal"
	case "supported-privilege-set":
		return open + ">" + strictSchedulingDenialFakeSupportedInner(resource) + close, true
	case "acl":
		return strictSchedulingDenialFakeACL(resource), true
	case "owner":
		return open + ">" + href("/principals/"+resource.owner+"/") + close, true
	case "current-user-privilege-set":
		current := strictSchedulingDenialFakeCurrent(resource, user)
		var value strings.Builder
		value.WriteString(open + ">")
		for _, key := range strictACEvaluationSortedKeys(current) {
			propertyPrefix := "D"
			if key.space == caldavNamespace {
				propertyPrefix = "C"
			}
			value.WriteString(`<D:privilege><` + propertyPrefix + `:` + key.local + `/></D:privilege>`)
		}
		value.WriteString(close)
		return value.String(), true
	case "schedule-default-calendar-URL":
		if resource.kind != "inbox" || !resource.defaultPresent {
			return "", false
		}
		value := open + ">"
		if resource.defaultHref != "" {
			value += href(resource.defaultHref + "/")
		}
		return value + close, true
	case "supported-calendar-component-set":
		if resource.kind != "calendar" {
			return "", false
		}
		var value strings.Builder
		value.WriteString(open + ">")
		for _, component := range []string{"VEVENT", "VTODO", "VFREEBUSY"} {
			if resource.components[component] {
				value.WriteString(`<C:comp name="` + component + `"/>`)
			}
		}
		value.WriteString(close)
		return value.String(), true
	case "schedule-calendar-transp":
		if resource.kind != "calendar" {
			return "", false
		}
		value := "OPAQUE"
		if resource.transparent {
			value = "TRANSPARENT"
		}
		return open + ">" + value + close, true
	}
	return "", false
}

func strictSchedulingDenialFakeWriteMultistatus(w http.ResponseWriter, resources []*strictSchedulingDenialFakeResource, requested []xml.Name, user string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = fmt.Fprint(w, `<D:multistatus xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">`)
	for _, resource := range resources {
		_, _ = fmt.Fprint(w, `<D:response><D:href>`+strictSchedulingDenialFakeEscape(strictSchedulingDenialFakeHref(resource))+`</D:href>`)
		var found strings.Builder
		var missing strings.Builder
		for _, name := range requested {
			value, ok := strictSchedulingDenialFakeProperty(resource, user, name.Space, name.Local)
			if ok {
				found.WriteString(value)
			} else {
				prefix := "D"
				if name.Space == caldavNamespace {
					prefix = "C"
				}
				missing.WriteString(`<` + prefix + `:` + name.Local + `/>`)
			}
		}
		if found.Len() > 0 {
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop>`+found.String()+`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
		}
		if missing.Len() > 0 {
			_, _ = fmt.Fprint(w, `<D:propstat><D:prop>`+missing.String()+`</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
		}
		_, _ = fmt.Fprint(w, `</D:response>`)
	}
	_, _ = fmt.Fprint(w, `</D:multistatus>`)
}

func (f *strictSchedulingDenialFake) servePropfind(w http.ResponseWriter, r *http.Request, resource *strictSchedulingDenialFakeResource, user string, body []byte) {
	var requested []xml.Name
	root, err := strictParseXML(body)
	if err == nil {
		if prop := strictXMLFirst(root, davNamespace, "prop"); prop != nil {
			for _, child := range prop.Children {
				requested = append(requested, child.Name)
			}
		}
	}
	if len(requested) == 0 {
		requested = []xml.Name{strictSchedulingDenialFakeXMLName(davNamespace, "resourcetype")}
	}
	resources := []*strictSchedulingDenialFakeResource{resource}
	if r.Header.Get("Depth") == "1" {
		var paths []string
		for path, candidate := range f.resources {
			if candidate.parent == resource.path {
				paths = append(paths, path)
			}
		}
		sort.Strings(paths)
		for _, path := range paths {
			resources = append(resources, f.resources[path])
		}
	}
	strictSchedulingDenialFakeWriteMultistatus(w, resources, requested, user)
}

func (f *strictSchedulingDenialFake) serveACL(w http.ResponseWriter, r *http.Request, resource *strictSchedulingDenialFakeResource, user string, body []byte) {
	if !strictSchedulingDenialFakeCurrent(resource, user)[strictSchedulingDenialDAVKey("write-acl")] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	root, err := strictParseXML(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var direct []strictSchedulingDenialFakeACE
	for _, node := range strictXMLChildren(root, davNamespace, "ace") {
		ace, err := strictSchedulingDenialFakeParseACE(node)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		direct = append(direct, ace)
	}
	faultProbe := false
	for _, ace := range direct {
		for _, privilege := range ace.privileges {
			if privilege == strictSchedulingDenialKey("schedule-query-freebusy") || privilege == strictSchedulingDenialKey("schedule-deliver") {
				faultProbe = true
			}
		}
	}
	mutate := func() {
		if f.fault == "merge-acl" {
			for _, incoming := range direct {
				replaced := false
				for index, existing := range resource.aces {
					if existing.protected || existing.inherited || existing.grant != incoming.grant || existing.principal != incoming.principal || existing.all != incoming.all || existing.authenticated != incoming.authenticated || existing.owner != incoming.owner {
						continue
					}
					resource.aces[index] = incoming
					replaced = true
					break
				}
				if !replaced {
					resource.aces = append(resource.aces, incoming)
				}
			}
		} else {
			var preserved []strictSchedulingDenialFakeACE
			for _, ace := range resource.aces {
				if ace.protected || ace.inherited {
					preserved = append(preserved, ace)
				}
			}
			resource.aces = append(preserved, direct...)
		}
		if f.fault == "unrelated-leak" && faultProbe {
			principal := direct[len(direct)-1].principal
			resource.aces = append(resource.aces, strictSchedulingDenialFakeMakeACE(principal, true, false, strictSchedulingDenialKey("schedule-deliver-invite")))
		}
		resource.current = nil
		resource.aclText = ""
	}
	if f.fault == "refuse-acl" || f.fault == "refuse-acl-once" || f.fault == "refused-mutation" && faultProbe {
		if f.fault == "refused-mutation" {
			mutate()
		}
		if f.fault == "refuse-acl-once" {
			f.fault = ""
		}
		w.WriteHeader(http.StatusForbidden)
		return
	}
	mutate()
	w.WriteHeader(http.StatusOK)
}

func (f *strictSchedulingDenialFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, _, _ := r.BasicAuth()
	path := strictSchedulingDenialFakePath(r.URL.Path)
	body, _ := io.ReadAll(r.Body)
	f.counters["total"]++
	f.counters[r.Method]++
	f.requests = append(f.requests, strictSchedulingDenialFakeRequest{method: r.Method, path: path, user: user, body: string(body)})
	if f.fault == "cleanup-teardown" && r.Method == "DELETE" && r.Header.Get("Apply-To-Redirect-Ref") == "T" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	resource := f.resources[path]
	if resource == nil && r.Method != "PUT" && r.Method != "MKCALENDAR" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if resource != nil && r.Method == "PROPFIND" && !strictSchedulingDenialFakeCurrent(resource, user)[strictSchedulingDenialDAVKey("read")] {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch r.Method {
	case "PROPFIND":
		f.servePropfind(w, r, resource, user, body)
	case "ACL":
		f.serveACL(w, r, resource, user, body)
	case "GET":
		f.serveGET(w, resource, user)
	case "PUT":
		f.servePUT(w, r, resource, user, path, body)
	case "MKCALENDAR":
		f.serveMKCALENDAR(w, resource, user, path, body)
	case "PROPPATCH":
		f.servePROPPATCH(w, resource, user, body)
	case "DELETE":
		f.serveDELETE(w, r, resource, user)
	case "POST":
		f.servePOST(w, resource, user, body)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func runStrictSchedulingDenialFakeCase(t *testing.T, id, fault string, overrides ...func(context.Context, *harness.T) error) (*strictSchedulingDenialFake, []harness.Result) {
	t.Helper()
	fake := newStrictSchedulingDenialFake(t, fault)
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	newClient := func(user string) *client.Client {
		cl, err := client.New(config.ClientConfig{Server: server.URL, User: user, Password: "secret"})
		if err != nil {
			t.Fatal(err)
		}
		return cl
	}
	features := strictSchedulingDenialFeatures()
	features.CalendarHome = "/calendars/alice/"
	features.CalendarHomeSet = []string{"/calendars/alice/"}
	features.CurrentPrincipal = "/principals/alice/"
	features.ScheduleInboxURL = "/inbox/alice/"
	features.ScheduleOutboxURL = "/outbox/alice/"
	results := &harness.Results{}
	runner := harness.New(harness.Options{
		Client: newClient("alice"), Client2: newClient("bob"), Features: features, Results: results, Seed: 34,
		FixturePrefixes: []string{"/calendars/", "/inbox/", "/outbox/"},
	})
	if len(overrides) != 0 {
		runner.Register(harness.Group{Name: "strict-scheduling-denial", Cases: []harness.Case{{
			ID: id, Group: "strict-scheduling-denial", Kind: harness.Negative,
			Requires: []string{"calendar-access", "acl"}, RequiresFunc: strictSchedulingDenialRequired, Run: overrides[0],
		}}})
	} else {
		registerStrictSchedulingDenial(runner)
	}
	runner.RunSelected(context.Background(), []string{id})
	return fake, results.Snapshot()
}

func strictSchedulingDenialFakeCounters(fake *strictSchedulingDenialFake) map[string]int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	values := map[string]int{}
	for key, value := range fake.counters {
		values[key] = value
	}
	return values
}

func strictSchedulingDenialFakeClean(t *testing.T, fake *strictSchedulingDenialFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for path, resource := range fake.resources {
		if resource.created {
			t.Errorf("generated resource leaked: %s", path)
		}
		if baseline, ok := fake.baselineACL[path]; ok && strictSchedulingDenialFakeBaselineACL(resource) != baseline {
			normalized := false
			if fake.fault == "merge-acl" && resource.kind == "inbox" && len(resource.aces) == 2 {
				other := "bob"
				if resource.owner == "bob" {
					other = "alice"
				}
				owner := resource.aces[0]
				grantee := resource.aces[1]
				current := strictSchedulingDenialFakeCurrent(resource, other)
				normalized = owner.principal == "/principals/"+resource.owner && owner.protected && owner.grant && grantee.principal == "/principals/"+other && grantee.grant && len(grantee.privileges) == 0 && len(current) == 0
			}
			if !normalized {
				t.Errorf("original ACL changed: %s", path)
			}
		}
		if baseline, ok := fake.baselineBodies[path]; ok && string(resource.body) != string(baseline) {
			t.Errorf("original body changed: %s", path)
		}
		if resource.kind == "inbox" {
			baseline := fake.baselineDefault[path]
			if baseline.Present != resource.defaultPresent || strictDefaultCalendarHref(baseline.Href) != strictDefaultCalendarHref(resource.defaultHref) {
				t.Errorf("original default calendar changed: %s", path)
			}
		}
	}
}
