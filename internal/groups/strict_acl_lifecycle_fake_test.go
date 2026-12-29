package groups

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

type strictACLLifecycleFakeACE struct {
	principal  string
	grant      bool
	privileges []string
	protected  bool
	inherited  string
}

type strictACLLifecycleFakeResource struct {
	body            string
	collection      bool
	principal       bool
	profile         string
	owner           string
	acl             []strictACLLifecycleFakeACE
	locks           map[string]string
	secondControls  int
	lockWasReleased bool
}

type strictACLLifecycleFakeExchange struct {
	user   string
	method string
	path   string
	body   []byte
	header http.Header
}

type strictACLLifecycleFakeOptions struct {
	relative            bool
	plainCreation       bool
	moveRefused         bool
	moveUndefinedMarker bool
	copyRefused         bool
	copyUnstable        bool
	noClass2            bool
	precontrolRefused   bool
	lockStatus          int
	fault               string
	profileFaultName    string
	profileFault        string
}

type strictACLLifecycleFake struct {
	mu        sync.Mutex
	objects   map[string]*strictACLLifecycleFakeResource
	baseline  map[string]*strictACLLifecycleFakeResource
	requests  []string
	exchanges []strictACLLifecycleFakeExchange
	options   strictACLLifecycleFakeOptions
	lockCalls int
}

var strictACLLifecycleFakePrivileges = []string{"read", "write", "bind", "unbind", "write-properties", "write-content", "read-acl", "read-current-user-privilege-set", "write-acl", "unlock"}

func strictACLLifecycleFakeEscape(value string) string {
	var builder strings.Builder
	_ = xml.EscapeText(&builder, []byte(value))
	return builder.String()
}

func strictACLLifecycleFakeHref(r *http.Request, fake *strictACLLifecycleFake, path string) string {
	if fake.options.relative {
		return path
	}
	return "http://" + r.Host + path
}

func strictACLLifecycleFakePath(value string) string {
	value = strings.TrimSpace(value)
	if parsed, err := url.Parse(value); err == nil && parsed.IsAbs() && parsed.Host != "" {
		value = parsed.EscapedPath()
	}
	if value == "" {
		return "/"
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return value
}

func strictACLLifecycleFakeLookupPath(value string) string {
	value = strictACLLifecycleFakePath(value)
	if value == "/principals/alice" {
		return "/principals/alice/"
	}
	if value == "/principals/bob" {
		return "/principals/bob/"
	}
	if value == "/home" {
		return "/home/"
	}
	return value
}

func strictACLLifecycleFakeParent(path string) string {
	trimmed := strings.TrimSuffix(path, "/")
	index := strings.LastIndex(trimmed, "/")
	if index <= 0 {
		return "/"
	}
	return trimmed[:index]
}

func strictACLLifecycleFakeDirectChild(path, parent string) bool {
	path = strings.TrimSuffix(path, "/")
	parent = strings.TrimSuffix(parent, "/")
	if parent == "" {
		parent = "/"
	}
	if path == parent {
		return false
	}
	prefix := parent
	if prefix != "/" {
		prefix += "/"
	}
	if !strings.HasPrefix(path, prefix) {
		return false
	}
	return !strings.Contains(strings.TrimPrefix(path, prefix), "/")
}

func strictACLLifecycleFakeProfilePath(path string) string {
	for _, segment := range strings.Split(path, "/") {
		if index := strings.Index(segment, "-acl-lifecycle-"); index >= 0 {
			profile := segment[index+len("-acl-lifecycle-"):]
			for _, suffix := range []string{"-sentinel.txt", ".txt"} {
				profile = strings.TrimSuffix(profile, suffix)
			}
			return profile
		}
	}
	return ""
}

func strictACLLifecycleFakeCloneACE(ace strictACLLifecycleFakeACE) strictACLLifecycleFakeACE {
	ace.privileges = append([]string(nil), ace.privileges...)
	return ace
}

func strictACLLifecycleFakeCloneACL(acl []strictACLLifecycleFakeACE) []strictACLLifecycleFakeACE {
	result := make([]strictACLLifecycleFakeACE, 0, len(acl))
	for _, ace := range acl {
		result = append(result, strictACLLifecycleFakeCloneACE(ace))
	}
	return result
}

func strictACLLifecycleFakeCloneResource(resource *strictACLLifecycleFakeResource) *strictACLLifecycleFakeResource {
	copy := *resource
	copy.acl = strictACLLifecycleFakeCloneACL(resource.acl)
	copy.locks = map[string]string{}
	for token, owner := range resource.locks {
		copy.locks[token] = owner
	}
	return &copy
}

func strictACLLifecycleFakeCloneObjects(objects map[string]*strictACLLifecycleFakeResource) map[string]*strictACLLifecycleFakeResource {
	result := map[string]*strictACLLifecycleFakeResource{}
	for path, resource := range objects {
		result[path] = strictACLLifecycleFakeCloneResource(resource)
	}
	return result
}

func strictACLLifecycleFakeCreationACL(fake *strictACLLifecycleFake, path, owner string) []strictACLLifecycleFakeACE {
	acl := []strictACLLifecycleFakeACE{{principal: owner, grant: true, privileges: append([]string(nil), strictACLLifecycleFakePrivileges...)}}
	if path == "/" || path == "/home/" {
		acl = append(acl, strictACLLifecycleFakeACE{principal: "/principals/bob/", grant: true, privileges: []string{"read"}})
	}
	if !fake.options.plainCreation {
		acl = append(acl,
			strictACLLifecycleFakeACE{principal: "/principals/alice/", grant: true, privileges: []string{"read"}, protected: true},
			strictACLLifecycleFakeACE{principal: "/principals/bob/", grant: true, privileges: []string{"read"}, inherited: "/home/"},
		)
	}
	if fake.options.copyUnstable && strings.Contains(path, "control-post") {
		acl = append(acl, strictACLLifecycleFakeACE{principal: "/principals/bob/", grant: true, privileges: []string{"unbind"}})
	}
	return acl
}

func strictACLLifecycleFakeNewResource(fake *strictACLLifecycleFake, path, owner string, collection bool) *strictACLLifecycleFakeResource {
	return &strictACLLifecycleFakeResource{collection: collection, profile: strictACLLifecycleFakeProfilePath(path), owner: owner, acl: strictACLLifecycleFakeCreationACL(fake, path, owner), locks: map[string]string{}}
}

func newStrictACLLifecycleFake(options strictACLLifecycleFakeOptions) *strictACLLifecycleFake {
	if options.lockStatus == 0 {
		options.lockStatus = http.StatusLocked
	}
	fake := &strictACLLifecycleFake{options: options, objects: map[string]*strictACLLifecycleFakeResource{}}
	fake.objects["/"] = strictACLLifecycleFakeNewResource(fake, "/", "/principals/alice/", true)
	fake.objects["/home/"] = strictACLLifecycleFakeNewResource(fake, "/home/", "/principals/alice/", true)
	original := strictACLLifecycleFakeNewResource(fake, "/home/original.txt", "/principals/alice/", false)
	original.body = "original"
	fake.objects["/home/original.txt"] = original
	for _, user := range []string{"alice", "bob"} {
		path := "/principals/" + user + "/"
		principal := strictACLLifecycleFakeNewResource(fake, path, path, false)
		principal.principal = true
		fake.objects[path] = principal
	}
	fake.baseline = strictACLLifecycleFakeCloneObjects(fake.objects)
	return fake
}

func strictACLLifecycleFakeUser(r *http.Request) string {
	user, _, ok := r.BasicAuth()
	if !ok || user != "alice" && user != "bob" {
		return ""
	}
	return user
}

func strictACLLifecycleFakeSamePrincipal(left, right string) bool {
	return strings.TrimRight(strictACLLifecycleFakePath(left), "/") == strings.TrimRight(strictACLLifecycleFakePath(right), "/")
}

func strictACLLifecycleFakeExpansion(privilege string) map[string]bool {
	result := map[string]bool{privilege: true}
	switch privilege {
	case "all":
		for _, local := range strictACLLifecycleFakePrivileges {
			result[local] = true
		}
	case "write":
		for _, local := range []string{"bind", "unbind", "write-properties", "write-content"} {
			result[local] = true
		}
	}
	return result
}

func strictACLLifecycleFakeEval(resource *strictACLLifecycleFakeResource, user, required string) bool {
	if user == "alice" {
		return true
	}
	if resource == nil {
		return false
	}
	principal := "/principals/" + user
	granted := map[string]bool{}
	for _, ace := range resource.acl {
		if !strictACLLifecycleFakeSamePrincipal(ace.principal, principal) && ace.principal != "all" && ace.principal != "authenticated" {
			continue
		}
		expanded := map[string]bool{}
		for _, privilege := range ace.privileges {
			for key := range strictACLLifecycleFakeExpansion(privilege) {
				expanded[key] = true
			}
		}
		if !expanded[required] {
			continue
		}
		if ace.grant {
			for key := range expanded {
				granted[key] = true
			}
			if granted[required] {
				return true
			}
			continue
		}
		if !granted[required] {
			return false
		}
	}
	return false
}

func strictACLLifecycleFakeSupported() string {
	entry := func(name, marker, children string) string {
		return `<D:supported-privilege><D:privilege><D:` + name + `/></D:privilege>` + marker + `<D:description xml:lang="en">` + name + `</D:description>` + children + `</D:supported-privilege>`
	}
	writeChildren := entry("bind", "", "") + entry("unbind", "", "") + entry("write-properties", "", "") + entry("write-content", "", "")
	write := entry("write", "", writeChildren)
	children := entry("read", "", "") + write + entry("read-acl", "", "") + entry("read-current-user-privilege-set", "", "") + entry("write-acl", "", "") + entry("unlock", "", "")
	return `<D:supported-privilege-set xmlns:D="DAV:">` + entry("all", "<D:abstract/>", children) + `</D:supported-privilege-set>`
}

func strictACLLifecycleFakeRenderACL(fake *strictACLLifecycleFake, r *http.Request, resource *strictACLLifecycleFakeResource) string {
	var builder strings.Builder
	builder.WriteString(`<D:acl xmlns:D="DAV:">`)
	for _, ace := range resource.acl {
		builder.WriteString(`<D:ace><D:principal>`)
		if ace.principal == "all" || ace.principal == "authenticated" {
			builder.WriteString(`<D:` + ace.principal + `/>`)
		} else {
			builder.WriteString(`<D:href>` + strictACLLifecycleFakeEscape(strictACLLifecycleFakeHref(r, fake, ace.principal)) + `</D:href>`)
		}
		builder.WriteString(`</D:principal>`)
		clause := "deny"
		if ace.grant {
			clause = "grant"
		}
		builder.WriteString(`<D:` + clause + `>`)
		for _, privilege := range ace.privileges {
			builder.WriteString(`<D:privilege><D:` + privilege + `/></D:privilege>`)
		}
		builder.WriteString(`</D:` + clause + `>`)
		if ace.protected {
			builder.WriteString(`<D:protected/>`)
		}
		if ace.inherited != "" {
			builder.WriteString(`<D:inherited><D:href>` + strictACLLifecycleFakeEscape(strictACLLifecycleFakeHref(r, fake, ace.inherited)) + `</D:href></D:inherited>`)
		}
		builder.WriteString(`</D:ace>`)
	}
	builder.WriteString(`</D:acl>`)
	return builder.String()
}

func strictACLLifecycleFakeParseACL(body []byte) ([]strictACLLifecycleFakeACE, error) {
	root, err := strictParseXML(body)
	if err != nil {
		return nil, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "acl" {
		return nil, fmt.Errorf("invalid ACL root")
	}
	var result []strictACLLifecycleFakeACE
	for _, node := range strictXMLChildren(root, davNamespace, "ace") {
		if strictXMLFirst(node, davNamespace, "protected") != nil || strictXMLFirst(node, davNamespace, "inherited") != nil {
			return nil, fmt.Errorf("client submitted a protected or inherited marker")
		}
		principal := strictXMLFirst(node, davNamespace, "principal")
		if principal == nil {
			return nil, fmt.Errorf("ACE omitted principal")
		}
		ace := strictACLLifecycleFakeACE{}
		if href := strictXMLFirst(principal, davNamespace, "href"); href != nil {
			ace.principal = strictACLLifecycleFakePath(strictXMLText(href))
		} else if all := strictXMLFirst(principal, davNamespace, "all"); all != nil {
			ace.principal = "all"
		} else if authenticated := strictXMLFirst(principal, davNamespace, "authenticated"); authenticated != nil {
			ace.principal = "authenticated"
		} else {
			return nil, fmt.Errorf("unsupported principal")
		}
		grant := strictXMLFirst(node, davNamespace, "grant")
		deny := strictXMLFirst(node, davNamespace, "deny")
		if grant != nil && deny != nil || grant == nil && deny == nil {
			return nil, fmt.Errorf("ACE requires one grant or deny")
		}
		ace.grant = grant != nil
		clause := grant
		if deny != nil {
			clause = deny
		}
		for _, wrapper := range strictXMLChildren(clause, davNamespace, "privilege") {
			if len(wrapper.Children) != 1 {
				return nil, fmt.Errorf("invalid privilege wrapper")
			}
			ace.privileges = append(ace.privileges, wrapper.Children[0].Name.Local)
		}
		result = append(result, ace)
	}
	return result, nil
}

func strictACLLifecycleFakeRequested(body []byte) map[string]bool {
	requested := map[string]bool{}
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	for {
		token, err := decoder.Token()
		if err != nil {
			return requested
		}
		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "propfind", "prop", "allprop", "propname":
			continue
		}
		requested[start.Name.Local] = true
	}
}

func strictACLLifecycleFakePropertyXML(local, value string, status int) string {
	if status != http.StatusOK {
		return `<D:` + local + ` xmlns:D="DAV:"/>`
	}
	return `<D:` + local + ` xmlns:D="DAV:">` + value + `</D:` + local + `>`
}

func strictACLLifecycleFakeLockdiscovery(fake *strictACLLifecycleFake, r *http.Request, path string, resource *strictACLLifecycleFakeResource) string {
	tokens := make([]string, 0, len(resource.locks))
	for token := range resource.locks {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)
	var builder strings.Builder
	for _, token := range tokens {
		builder.WriteString(`<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:locktoken><D:href>`)
		builder.WriteString(strictACLLifecycleFakeEscape(token))
		builder.WriteString(`</D:href></D:locktoken><D:lockroot><D:href>`)
		builder.WriteString(strictACLLifecycleFakeEscape(strictACLLifecycleFakeHref(r, fake, path)))
		builder.WriteString(`</D:href></D:lockroot><D:timeout>Second-300</D:timeout></D:activelock>`)
	}
	return builder.String()
}

func strictACLLifecycleFakeProperty(fake *strictACLLifecycleFake, r *http.Request, path string, resource *strictACLLifecycleFakeResource, local, user string) (string, int) {
	href := func(value string) string { return strictACLLifecycleFakeHref(r, fake, value) }
	switch local {
	case "supported-privilege-set":
		rendered := strictACLLifecycleFakeSupported()
		return strings.TrimSuffix(strings.TrimPrefix(rendered, `<D:supported-privilege-set xmlns:D="DAV:">`), `</D:supported-privilege-set>`), http.StatusOK
	case "acl":
		rendered := strictACLLifecycleFakeRenderACL(fake, r, resource)
		return strings.TrimSuffix(strings.TrimPrefix(rendered, `<D:acl xmlns:D="DAV:">`), `</D:acl>`), http.StatusOK
	case "acl-restrictions":
		return "", http.StatusOK
	case "owner":
		return `<D:href>` + strictACLLifecycleFakeEscape(href(resource.owner)) + `</D:href>`, http.StatusOK
	case "group", "inherited-acl-set":
		return "", http.StatusNotFound
	case "resourcetype":
		if resource.principal {
			return `<D:principal/>`, http.StatusOK
		}
		if resource.collection {
			return `<D:collection/>`, http.StatusOK
		}
		return "", http.StatusOK
	case "current-user-principal":
		return `<D:href>` + strictACLLifecycleFakeEscape(href("/principals/"+user+"/")) + `</D:href>`, http.StatusOK
	case "principal-URL":
		if !resource.principal {
			return "", http.StatusNotFound
		}
		return `<D:href>` + strictACLLifecycleFakeEscape(href(path)) + `</D:href>`, http.StatusOK
	case "group-membership":
		if !resource.principal {
			return "", http.StatusNotFound
		}
		return "", http.StatusOK
	case "lockdiscovery":
		return strictACLLifecycleFakeLockdiscovery(fake, r, path, resource), http.StatusOK
	}
	return "", http.StatusNotFound
}

func strictACLLifecycleFakeResponse(fake *strictACLLifecycleFake, r *http.Request, path string, resource *strictACLLifecycleFakeResource, requested map[string]bool, user string) string {
	locals := make([]string, 0, len(requested))
	for local := range requested {
		locals = append(locals, local)
	}
	sort.Strings(locals)
	var ok, missing []string
	for _, local := range locals {
		value, status := strictACLLifecycleFakeProperty(fake, r, path, resource, local, user)
		item := strictACLLifecycleFakePropertyXML(local, value, status)
		if status == http.StatusOK {
			ok = append(ok, item)
		} else {
			missing = append(missing, item)
		}
	}
	var builder strings.Builder
	builder.WriteString(`<D:response><D:href>` + strictACLLifecycleFakeEscape(strictACLLifecycleFakeHref(r, fake, path)) + `</D:href>`)
	if len(ok) > 0 {
		builder.WriteString(`<D:propstat><D:prop>` + strings.Join(ok, "") + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	}
	if len(missing) > 0 {
		builder.WriteString(`<D:propstat><D:prop>` + strings.Join(missing, "") + `</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
	}
	builder.WriteString(`</D:response>`)
	return builder.String()
}

func strictACLLifecycleFakeWriteMultistatus(w http.ResponseWriter, responses []string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:">`+strings.Join(responses, "")+`</D:multistatus>`)
}

func strictACLLifecycleFakeProfile(fake *strictACLLifecycleFake, path string) string {
	if resource := fake.objects[path]; resource != nil && resource.profile != "" {
		return resource.profile
	}
	return strictACLLifecycleFakeProfilePath(path)
}

func strictACLLifecycleFakeFault(fake *strictACLLifecycleFake, path string) string {
	if fake.options.profileFaultName == strictACLLifecycleFakeProfile(fake, path) {
		return fake.options.profileFault
	}
	return fake.options.fault
}

func strictACLLifecycleFakeCounters(fake *strictACLLifecycleFake) map[string]int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	counts := map[string]int{"total": len(fake.requests)}
	for _, request := range fake.requests {
		counts[strings.SplitN(request, " ", 2)[0]]++
	}
	return counts
}

func strictACLLifecycleFakeReset(fake *strictACLLifecycleFake) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.objects = strictACLLifecycleFakeCloneObjects(fake.baseline)
	fake.lockCalls = 0
}

func strictACLLifecycleFakeClean(t *testing.T, fake *strictACLLifecycleFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.objects) != len(fake.baseline) {
		t.Errorf("fake object count = %d, want baseline %d", len(fake.objects), len(fake.baseline))
	}
	for path, want := range fake.baseline {
		got := fake.objects[path]
		if got == nil || got.body != want.body || got.collection != want.collection || got.principal != want.principal || !reflect.DeepEqual(got.acl, want.acl) || !reflect.DeepEqual(got.locks, want.locks) {
			t.Errorf("fake baseline changed at %s", path)
		}
	}
}

func strictACLLifecycleFakeExchanges(fake *strictACLLifecycleFake) []strictACLLifecycleFakeExchange {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	result := make([]strictACLLifecycleFakeExchange, len(fake.exchanges))
	for index, exchange := range fake.exchanges {
		result[index] = strictACLLifecycleFakeExchange{user: exchange.user, method: exchange.method, path: exchange.path, body: append([]byte(nil), exchange.body...), header: exchange.header.Clone()}
	}
	return result
}
