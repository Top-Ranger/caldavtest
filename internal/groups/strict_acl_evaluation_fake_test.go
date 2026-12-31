package groups

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
)

type strictACEvaluationFakeRequest struct {
	method      string
	path        string
	depth       string
	body        string
	destination string
}

type strictACEvaluationFakeACE struct {
	principal  string
	grant      bool
	privileges []string
	protected  bool
	inherited  string
}

type strictACEvaluationFakeResource struct {
	path        string
	collection  bool
	principal   bool
	body        []byte
	acl         []strictACEvaluationFakeACE
	inheritRoot string
	dynamicRoot bool
	displayname string
}

type strictACEvaluationFake struct {
	mu           sync.Mutex
	fault        string
	resources    map[string]*strictACEvaluationFakeResource
	baseline     map[string]*strictACEvaluationFakeResource
	requests     []strictACEvaluationFakeRequest
	testACLIndex int
	moveIndex    int
}

func strictACEvaluationFakePath(value string) string {
	if value == "" {
		return "/"
	}
	if u, err := url.Parse(value); err == nil && u.IsAbs() {
		value = u.EscapedPath()
	}
	value = path.Clean("/" + strings.TrimPrefix(value, "/"))
	if value == "." {
		return "/"
	}
	return value
}

func strictACEvaluationFakeParent(value string) string {
	return strictACEvaluationFakePath(path.Dir(strictACEvaluationFakePath(value)))
}

func strictACEvaluationFakeCloneACE(ace strictACEvaluationFakeACE) strictACEvaluationFakeACE {
	ace.privileges = append([]string(nil), ace.privileges...)
	return ace
}

func strictACEvaluationFakeCloneACL(acl []strictACEvaluationFakeACE) []strictACEvaluationFakeACE {
	clone := make([]strictACEvaluationFakeACE, 0, len(acl))
	for _, ace := range acl {
		clone = append(clone, strictACEvaluationFakeCloneACE(ace))
	}
	return clone
}

func strictACEvaluationFakeCloneResources(resources map[string]*strictACEvaluationFakeResource) map[string]*strictACEvaluationFakeResource {
	clone := map[string]*strictACEvaluationFakeResource{}
	for key, resource := range resources {
		copy := *resource
		copy.body = append([]byte(nil), resource.body...)
		copy.acl = strictACEvaluationFakeCloneACL(resource.acl)
		clone[key] = &copy
	}
	return clone
}

func strictACEvaluationFakeBaselineACL() []strictACEvaluationFakeACE {
	return []strictACEvaluationFakeACE{
		{principal: "/principals/alice", grant: true, privileges: []string{"read", "write", "read-acl", "read-current-user-privilege-set", "write-acl"}},
		{principal: "/principals/bob", grant: true, privileges: []string{"read", "read-current-user-privilege-set"}},
	}
}

func (f *strictACEvaluationFake) baselineACL() []strictACEvaluationFakeACE {
	acl := strictACEvaluationFakeBaselineACL()
	if f.fault == "no-common-aggregate" {
		acl[0].privileges = []string{"read", "bind", "unbind", "write-properties", "write-content", "read-acl", "read-current-user-privilege-set", "write-acl"}
	}
	if f.fault == "baseline-confounded" {
		acl = append([]strictACEvaluationFakeACE{{principal: "/principals/bob", grant: true, privileges: []string{"write"}}}, acl...)
	}
	return acl
}

func newStrictACEvaluationFake(fault string) *strictACEvaluationFake {
	fake := &strictACEvaluationFake{fault: fault, resources: map[string]*strictACEvaluationFakeResource{}}
	fake.resources["/"] = &strictACEvaluationFakeResource{path: "/", collection: true, acl: fake.baselineACL()}
	fake.resources["/home"] = &strictACEvaluationFakeResource{path: "/home", collection: true, acl: fake.baselineACL()}
	fake.resources["/home/existing.txt"] = &strictACEvaluationFakeResource{path: "/home/existing.txt", body: []byte("existing"), acl: fake.baselineACL(), displayname: "existing"}
	for _, user := range []string{"alice", "bob"} {
		principal := "/principals/" + user
		fake.resources[principal] = &strictACEvaluationFakeResource{path: principal, principal: true, acl: fake.baselineACL(), displayname: user}
	}
	fake.baseline = strictACEvaluationFakeCloneResources(fake.resources)
	return fake
}

func strictACEvaluationFakeExpansion(privilege string) map[string]bool {
	values := map[string]bool{privilege: true}
	switch privilege {
	case "all":
		for _, local := range []string{"read", "write", "bind", "unbind", "write-properties", "write-content", "read-acl", "read-current-user-privilege-set", "write-acl"} {
			values[local] = true
		}
	case "write":
		for _, local := range []string{"bind", "unbind", "write-properties", "write-content"} {
			values[local] = true
		}
	}
	return values
}

func strictACEvaluationFakeMatch(ace strictACEvaluationFakeACE) bool {
	return ace.principal == "/principals/bob" || ace.principal == "all" || ace.principal == "authenticated"
}

func strictACEvaluationFakeEval(acl []strictACEvaluationFakeACE, required map[string]bool, fault string) bool {
	granted := map[string]bool{}
	var last *bool
	for _, ace := range acl {
		if !strictACEvaluationFakeMatch(ace) {
			continue
		}
		expanded := map[string]bool{}
		for _, privilege := range ace.privileges {
			closure := strictACEvaluationFakeExpansion(privilege)
			if fault == "aggregate-ignored" || fault == "deny-aggregate-ignored" && !ace.grant {
				closure = map[string]bool{privilege: true}
			}
			for key := range closure {
				expanded[key] = true
			}
		}
		affects := false
		for key := range required {
			if expanded[key] {
				affects = true
				break
			}
		}
		if !affects {
			continue
		}
		if fault == "early-termination-ignored" || fault == "later-grant-rescues" {
			value := ace.grant
			last = &value
			continue
		}
		if ace.grant {
			for key := range expanded {
				granted[key] = true
			}
			complete := true
			for key := range required {
				if !granted[key] {
					complete = false
					break
				}
			}
			if complete {
				return true
			}
			continue
		}
		for key := range required {
			if expanded[key] && !granted[key] {
				return false
			}
		}
	}
	if last != nil {
		return *last
	}
	return false
}

func strictACEvaluationFakeHasTestACE(resource *strictACEvaluationFakeResource) bool {
	for _, ace := range resource.acl {
		if ace.principal != "/principals/bob" {
			continue
		}
		for _, privilege := range ace.privileges {
			switch privilege {
			case "write", "bind", "unbind", "write-properties", "write-content":
				return true
			}
		}
	}
	return false
}

func strictACEvaluationFakeCurrent(resource *strictACEvaluationFakeResource, fault string) []string {
	values := []string{}
	evalFault := fault
	if fault == "early-termination-ignored" || fault == "later-grant-rescues" {
		evalFault = ""
	}
	for _, privilege := range []string{"bind", "read", "read-acl", "read-current-user-privilege-set", "unbind", "write", "write-acl", "write-content", "write-properties"} {
		if strictACEvaluationFakeEval(resource.acl, map[string]bool{privilege: true}, evalFault) {
			values = append(values, privilege)
		}
	}
	if strictACEvaluationFakeHasTestACE(resource) {
		switch fault {
		case "current-missing":
			filtered := values[:0]
			for _, privilege := range values {
				if privilege != "bind" {
					filtered = append(filtered, privilege)
				}
			}
			values = filtered
		case "current-extra":
			values = append(values, "write-acl")
		}
	} else if fault == "baseline-mismatch" {
		values = append(values, "write-acl")
	}
	sort.Strings(values)
	return values
}

func strictACEvaluationFakeSupported(fault string) string {
	writeAbstract := ""
	if fault == "no-common-aggregate" {
		writeAbstract = "<D:abstract/>"
	}
	entry := func(name, marker, children string) string {
		return `<D:supported-privilege><D:privilege><D:` + name + `/></D:privilege>` + marker + `<D:description xml:lang="en">` + name + `</D:description>` + children + `</D:supported-privilege>`
	}
	writeChildren := entry("bind", "", "") + entry("unbind", "", "") + entry("write-properties", "", "") + entry("write-content", "", "")
	write := entry("write", writeAbstract, writeChildren)
	children := entry("read", "", "") + write + entry("read-acl", "", "") + entry("read-current-user-privilege-set", "", "") + entry("write-acl", "", "")
	return `<D:supported-privilege-set xmlns:D="DAV:">` + entry("all", "<D:abstract/>", children) + `</D:supported-privilege-set>`
}

func strictACEvaluationFakeRenderACL(acl []strictACEvaluationFakeACE, absolute func(string) string) string {
	var body strings.Builder
	body.WriteString(`<D:acl xmlns:D="DAV:">`)
	for _, ace := range acl {
		body.WriteString(`<D:ace><D:principal>`)
		switch ace.principal {
		case "all", "authenticated", "unauthenticated":
			body.WriteString(`<D:` + ace.principal + `/>`)
		default:
			body.WriteString(`<D:href>` + absolute(ace.principal) + `</D:href>`)
		}
		body.WriteString(`</D:principal>`)
		clause := "deny"
		if ace.grant {
			clause = "grant"
		}
		body.WriteString(`<D:` + clause + `>`)
		for _, privilege := range ace.privileges {
			body.WriteString(`<D:privilege><D:` + privilege + `/></D:privilege>`)
		}
		body.WriteString(`</D:` + clause + `>`)
		if ace.protected {
			body.WriteString(`<D:protected/>`)
		}
		if ace.inherited != "" {
			body.WriteString(`<D:inherited><D:href>` + absolute(ace.inherited) + `</D:href></D:inherited>`)
		}
		body.WriteString(`</D:ace>`)
	}
	body.WriteString(`</D:acl>`)
	return body.String()
}

func strictACEvaluationFakeProperty(resource *strictACEvaluationFakeResource, local, user string, fake *strictACEvaluationFake, absolute func(string) string) (string, int) {
	switch local {
	case "supported-privilege-set":
		return strictACEvaluationFakeSupported(fake.fault), http.StatusOK
	case "acl":
		return strictACEvaluationFakeRenderACL(resource.acl, absolute), http.StatusOK
	case "acl-restrictions":
		value := `<D:acl-restrictions xmlns:D="DAV:">`
		if fake.fault == "grant-only" {
			value += `<D:grant-only/>`
		}
		if fake.fault == "deny-before-grant" {
			value += `<D:deny-before-grant/>`
		}
		return value + `</D:acl-restrictions>`, http.StatusOK
	case "owner":
		return `<D:owner xmlns:D="DAV:"><D:href>` + absolute("/principals/alice") + `</D:href></D:owner>`, http.StatusOK
	case "group":
		return `<D:group xmlns:D="DAV:"/>`, http.StatusOK
	case "resourcetype":
		value := `<D:resourcetype xmlns:D="DAV:">`
		if resource.collection {
			value += `<D:collection/>`
		}
		if resource.principal {
			value += `<D:principal/>`
		}
		return value + `</D:resourcetype>`, http.StatusOK
	case "inherited-acl-set":
		value := `<D:inherited-acl-set xmlns:D="DAV:">`
		if resource.inheritRoot != "" {
			value += `<D:href>` + absolute(resource.inheritRoot) + `</D:href>`
		}
		return value + `</D:inherited-acl-set>`, http.StatusOK
	case "current-user-privilege-set":
		if fake.fault == "current-shape" && strictACEvaluationFakeHasTestACE(resource) {
			return `<D:current-user-privilege-set xmlns:D="DAV:"><D:read/></D:current-user-privilege-set>`, http.StatusOK
		}
		value := `<D:current-user-privilege-set xmlns:D="DAV:">`
		for _, privilege := range strictACEvaluationFakeCurrent(resource, fake.fault) {
			value += `<D:privilege><D:` + privilege + `/></D:privilege>`
		}
		return value + `</D:current-user-privilege-set>`, http.StatusOK
	case "current-user-principal":
		return `<D:current-user-principal xmlns:D="DAV:"><D:href>` + absolute("/principals/"+user) + `</D:href></D:current-user-principal>`, http.StatusOK
	case "principal-URL":
		return `<D:principal-URL xmlns:D="DAV:"><D:href>` + absolute(resource.path) + `</D:href></D:principal-URL>`, http.StatusOK
	case "group-membership":
		return `<D:group-membership xmlns:D="DAV:"/>`, http.StatusOK
	case "displayname":
		return `<D:displayname xmlns:D="DAV:">` + resource.displayname + `</D:displayname>`, http.StatusOK
	}
	return `<D:` + local + ` xmlns:D="DAV:"/>`, http.StatusNotFound
}

func strictACEvaluationFakeResponse(resource *strictACEvaluationFakeResource, requested []string, user string, fake *strictACEvaluationFake, absolute func(string) string) string {
	var body strings.Builder
	body.WriteString(`<D:response><D:href>` + absolute(resource.path) + `</D:href>`)
	for _, local := range requested {
		value, code := strictACEvaluationFakeProperty(resource, local, user, fake, absolute)
		body.WriteString(`<D:propstat><D:prop>` + value + `</D:prop><D:status>` + fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code)) + `</D:status></D:propstat>`)
	}
	body.WriteString(`</D:response>`)
	return body.String()
}

func strictACEvaluationFakeRequested(root *strictPrincipalSearchFakeNode) []string {
	prop := strictPrincipalSearchFakeFirst(root, davNamespace, "prop")
	var requested []string
	if prop == nil {
		return requested
	}
	for _, content := range prop.content {
		if content.child != nil {
			requested = append(requested, content.child.name.Local)
		}
	}
	return requested
}

func strictACEvaluationFakeClean(t *testing.T, fake *strictACEvaluationFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if !reflect.DeepEqual(fake.resources, fake.baseline) {
		t.Errorf("fake resource baseline differs")
	}
}

func strictACEvaluationFakeCounters(fake *strictACEvaluationFake) map[string]int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	counts := map[string]int{}
	for _, request := range fake.requests {
		counts[request.method]++
		counts["total"]++
	}
	return counts
}

func strictACEvaluationFakeReset(fake *strictACEvaluationFake) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.resources = strictACEvaluationFakeCloneResources(fake.baseline)
}

func strictACEvaluationFakeError(code int) string {
	return fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code))
}

func strictACEvaluationFakeNeedPrivileges(resource, privilege string, absolute func(string) string) []byte {
	return []byte(`<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>` + absolute(resource) + `</D:href><D:privilege><D:` + privilege + `/></D:privilege></D:resource></D:need-privileges></D:error>`)
}

func strictACEvaluationFakeParseACL(body []byte) ([]strictACEvaluationFakeACE, error) {
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		return nil, err
	}
	if root.name.Space != davNamespace || root.name.Local != "acl" {
		return nil, fmt.Errorf("wrong ACL root")
	}
	var acl []strictACEvaluationFakeACE
	for _, content := range root.content {
		node := content.child
		if node == nil || node.name.Space != davNamespace || node.name.Local != "ace" {
			continue
		}
		principalNode := strictPrincipalSearchFakeFirst(node, davNamespace, "principal")
		if principalNode == nil || len(principalNode.content) == 0 {
			return nil, fmt.Errorf("missing principal")
		}
		choice := principalNode.content[0].child
		if choice == nil {
			return nil, fmt.Errorf("missing principal choice")
		}
		ace := strictACEvaluationFakeACE{principal: choice.name.Local}
		if choice.name.Local == "href" {
			ace.principal = strictACEvaluationFakePath(strictPrincipalSearchFakeText(choice))
		}
		grant := strictPrincipalSearchFakeFirst(node, davNamespace, "grant")
		deny := strictPrincipalSearchFakeFirst(node, davNamespace, "deny")
		clause := grant
		ace.grant = true
		if clause == nil {
			clause = deny
			ace.grant = false
		}
		if clause == nil {
			return nil, fmt.Errorf("missing grant or deny")
		}
		for _, entry := range clause.content {
			wrapper := entry.child
			if wrapper == nil || wrapper.name.Local != "privilege" || len(wrapper.content) != 1 || wrapper.content[0].child == nil {
				continue
			}
			ace.privileges = append(ace.privileges, wrapper.content[0].child.name.Local)
		}
		if inherited := strictPrincipalSearchFakeFirst(node, davNamespace, "inherited"); inherited != nil {
			ace.inherited = strictPrincipalSearchFakeText(strictPrincipalSearchFakeFirst(inherited, davNamespace, "href"))
		}
		ace.protected = strictPrincipalSearchFakeFirst(node, davNamespace, "protected") != nil
		acl = append(acl, ace)
	}
	return acl, nil
}

func strictACEvaluationFakeUser(r *http.Request) string {
	user, _, _ := r.BasicAuth()
	return user
}

func strictACEvaluationFakeAbsolute(r *http.Request, fake *strictACEvaluationFake) func(string) string {
	return func(value string) string {
		if fake.fault != "absolute-hrefs" || value == "all" || value == "authenticated" || value == "unauthenticated" {
			return value
		}
		if u, err := url.Parse(value); err == nil && u.IsAbs() {
			return value
		}
		return "http://" + r.Host + strictACEvaluationFakePath(value)
	}
}

func strictACEvaluationFakeWriteMultistatus(w http.ResponseWriter, responses []string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:">` + strings.Join(responses, "") + `</D:multistatus>`))
}

func strictACEvaluationFakeIOError(w http.ResponseWriter, err error) {
	_ = err
	w.WriteHeader(http.StatusBadRequest)
}

func (f *strictACEvaluationFake) servePropfind(w http.ResponseWriter, r *http.Request, resource *strictACEvaluationFakeResource, root *strictPrincipalSearchFakeNode) {
	path := strictACEvaluationFakePath(r.URL.Path)
	depth := r.Header.Get("Depth")
	requested := strictACEvaluationFakeRequested(root)
	if f.fault == "home-refused" && path == "/home" && depth == "1" || f.fault == "hidden-current" && strictACEvaluationFakeRequestsProperty(requested, "current-user-privilege-set") {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if strictACEvaluationFakeHasTestACE(resource) && f.fault == "malformed-acl" && strictACEvaluationFakeRequestsProperty(requested, "acl") {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`not-xml`))
		return
	}
	if strictACEvaluationFakeHasTestACE(resource) && f.fault == "wrong-root" && strictACEvaluationFakeRequestsProperty(requested, "acl") {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<D:wrong xmlns:D="DAV:"/>`))
		return
	}
	absolute := strictACEvaluationFakeAbsolute(r, f)
	paths := []string{path}
	if depth == "1" {
		var children []string
		for candidate := range f.resources {
			if candidate != path && strictACEvaluationFakeParent(candidate) == path {
				children = append(children, candidate)
			}
		}
		sort.Strings(children)
		paths = append(paths, children...)
	}
	user := strictACEvaluationFakeUser(r)
	responses := []string{}
	for _, candidate := range paths {
		member := f.resources[candidate]
		if member == nil {
			continue
		}
		responses = append(responses, strictACEvaluationFakeResponse(member, requested, user, f, absolute))
	}
	strictACEvaluationFakeWriteMultistatus(w, responses)
}

func strictACEvaluationFakeRequestsProperty(requested []string, local string) bool {
	for _, candidate := range requested {
		if candidate == local {
			return true
		}
	}
	return false
}

func (f *strictACEvaluationFake) inheritACL(root, child *strictACEvaluationFakeResource, test bool) {
	child.acl = strictACEvaluationFakeCloneACL(root.acl)
	child.inheritRoot = root.path
	for index := range child.acl {
		child.acl[index].inherited = root.path
		if test {
			switch f.fault {
			case "copied-inheritance":
				child.acl[index].inherited = ""
			case "wrong-inherited-href":
				child.acl[index].inherited = "/wrong"
			case "cross-origin-inherited":
				child.acl[index].inherited = "https://evil.invalid/wrong"
			}
		}
	}
}

func (f *strictACEvaluationFake) serveMKCOL(w http.ResponseWriter, r *http.Request) {
	path := strictACEvaluationFakePath(r.URL.Path)
	if f.fault == "mkcol-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	parent := f.resources[strictACEvaluationFakeParent(path)]
	if parent == nil || !parent.collection {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if f.resources[path] != nil {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	resource := &strictACEvaluationFakeResource{path: path, collection: true, acl: f.baselineACL(), displayname: path}
	if parent.path == "/home" && strings.Contains(path, "acl-evaluation-inherited-root") {
		resource.dynamicRoot = true
	}
	for ancestor := parent; ancestor != nil && ancestor.path != "/"; ancestor = f.resources[strictACEvaluationFakeParent(ancestor.path)] {
		if ancestor.dynamicRoot {
			f.inheritACL(ancestor, resource, false)
			break
		}
	}
	f.resources[path] = resource
	w.WriteHeader(http.StatusCreated)
}

func (f *strictACEvaluationFake) servePUT(w http.ResponseWriter, r *http.Request, body []byte) {
	path := strictACEvaluationFakePath(r.URL.Path)
	if f.fault == "put-refused" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	parent := f.resources[strictACEvaluationFakeParent(path)]
	if parent == nil || !parent.collection {
		w.WriteHeader(http.StatusConflict)
		return
	}
	status := http.StatusCreated
	resource := f.resources[path]
	if resource == nil {
		resource = &strictACEvaluationFakeResource{path: path, acl: f.baselineACL(), displayname: path}
		f.resources[path] = resource
	} else {
		status = http.StatusNoContent
	}
	resource.body = append([]byte(nil), body...)
	w.WriteHeader(status)
}

func strictACEvaluationFakeBobWrite(acl []strictACEvaluationFakeACE, grant bool) bool {
	for _, ace := range acl {
		if ace.principal != "/principals/bob" || ace.grant != grant {
			continue
		}
		for _, privilege := range ace.privileges {
			switch privilege {
			case "write", "bind", "unbind", "write-properties", "write-content":
				return true
			}
		}
	}
	return false
}

func strictACEvaluationFakeExpandedRequest(acl []strictACEvaluationFakeACE) bool {
	for _, ace := range acl {
		if ace.principal != "/principals/bob" || !ace.grant || len(ace.privileges) < 2 {
			continue
		}
		for _, privilege := range ace.privileges {
			if privilege == "write" || privilege == "bind" {
				return true
			}
		}
	}
	return false
}

func (f *strictACEvaluationFake) serveACL(w http.ResponseWriter, r *http.Request, body []byte) {
	path := strictACEvaluationFakePath(r.URL.Path)
	resource := f.resources[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	acl, err := strictACEvaluationFakeParseACL(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	test := strictACEvaluationFakeBobWrite(acl, true) && strictACEvaluationFakeBobWrite(acl, false)
	if test {
		f.testACLIndex++
	}
	if test && f.fault == "status-500" && f.testACLIndex == 1 {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if test && f.fault == "refuse-central" && f.testACLIndex == 1 || test && f.fault == "no-mixed" && f.testACLIndex == 7 || test && f.fault == "target-refused" && f.testACLIndex == 2 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	expanded := strictACEvaluationFakeExpandedRequest(acl)
	if expanded && f.fault == "no-expanded" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if test && f.fault == "acl-reordered" && f.testACLIndex == 1 {
		for index := len(acl) - 1; index > 0; index-- {
			if acl[index].principal == "/principals/bob" && acl[index-1].principal == "/principals/bob" {
				acl[index], acl[index-1] = acl[index-1], acl[index]
				break
			}
		}
	}
	if test && f.fault == "baseline-mutation" && f.testACLIndex == 1 {
		filtered := acl[:0]
		for _, ace := range acl {
			if ace.principal != "/principals/alice" {
				filtered = append(filtered, ace)
			}
		}
		acl = filtered
	}
	resource.acl = strictACEvaluationFakeCloneACL(acl)
	if resource.dynamicRoot && !(f.fault == "no-inheritance" && strictACEvaluationFakeHasTestACE(resource)) {
		for _, child := range f.resources {
			if child.inheritRoot == resource.path {
				f.inheritACL(resource, child, strictACEvaluationFakeHasTestACE(resource))
			}
		}
	}
	if expanded && f.fault == "refused-mutation" || test && f.fault == "refused-target-mutation" && f.testACLIndex == 2 {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (f *strictACEvaluationFake) serveMOVE(w http.ResponseWriter, r *http.Request) {
	f.moveIndex++
	sourcePath := strictACEvaluationFakePath(r.URL.Path)
	destinationPath := strictACEvaluationFakePath(r.Header.Get("Destination"))
	source := f.resources[sourcePath]
	destination := f.resources[destinationPath]
	sourceParent := f.resources[strictACEvaluationFakeParent(sourcePath)]
	targetParent := f.resources[strictACEvaluationFakeParent(destinationPath)]
	if source == nil || source.collection || destination != nil || sourceParent == nil || targetParent == nil {
		w.WriteHeader(http.StatusConflict)
		return
	}
	evalFault := f.fault
	if f.fault == "later-grant-rescues" && f.moveIndex == 1 {
		evalFault = ""
	}
	sourceAllowed := strictACEvaluationFakeEval(sourceParent.acl, map[string]bool{"unbind": true}, evalFault)
	targetAllowed := strictACEvaluationFakeEval(targetParent.acl, map[string]bool{"bind": true}, evalFault)
	allow := sourceAllowed && targetAllowed
	if f.fault == "grant-first-denied" && f.moveIndex == 1 {
		allow = false
	}
	if f.fault == "deny-first-allowed" && f.moveIndex == 2 {
		allow = true
	}
	absolute := strictACEvaluationFakeAbsolute(r, f)
	if allow {
		moved := *source
		moved.path = destinationPath
		moved.body = append([]byte(nil), source.body...)
		moved.acl = strictACEvaluationFakeCloneACL(source.acl)
		f.resources[destinationPath] = &moved
		delete(f.resources, sourcePath)
		if f.fault == "move-mutation" && f.moveIndex == 1 {
			sourceParent.acl = append(sourceParent.acl, strictACEvaluationFakeACE{principal: "/principals/bob", grant: false, privileges: []string{"read"}})
		}
		if f.fault == "sentinel-mutation" && f.moveIndex == 1 {
			for _, resource := range f.resources {
				if strings.Contains(resource.path, "acl-evaluation-sentinel") {
					resource.body = []byte("mutated")
				}
			}
		}
		if f.fault == "inherited-root-mutation" && f.moveIndex == 5 {
			for _, resource := range f.resources {
				if resource.dynamicRoot {
					resource.acl = append(resource.acl, strictACEvaluationFakeACE{principal: "/principals/bob", grant: false, privileges: []string{"read"}})
				}
			}
		}
		w.WriteHeader(http.StatusCreated)
		return
	}
	resource := sourceParent.path
	privilege := "unbind"
	if sourceAllowed {
		resource = targetParent.path
		privilege = "bind"
	}
	if f.fault == "move-partial" && f.moveIndex == 2 {
		delete(f.resources, sourcePath)
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write(strictACEvaluationFakeNeedPrivileges(resource, privilege, absolute))
}

func (f *strictACEvaluationFake) serveGET(w http.ResponseWriter, r *http.Request) {
	resource := f.resources[strictACEvaluationFakePath(r.URL.Path)]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(resource.body)
}

func (f *strictACEvaluationFake) serveDELETE(w http.ResponseWriter, r *http.Request) {
	path := strictACEvaluationFakePath(r.URL.Path)
	if f.fault == "cleanup-refused" && f.baseline[path] == nil {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if f.resources[path] == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	for candidate := range f.resources {
		if candidate == path || strings.HasPrefix(candidate, strings.TrimRight(path, "/")+"/") {
			delete(f.resources, candidate)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *strictACEvaluationFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		strictACEvaluationFakeIOError(w, err)
		return
	}
	user := strictACEvaluationFakeUser(r)
	if user != "alice" && user != "bob" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.requests = append(f.requests, strictACEvaluationFakeRequest{method: r.Method, path: r.URL.Path, depth: r.Header.Get("Depth"), body: string(body), destination: r.Header.Get("Destination")})
	resource := f.resources[strictACEvaluationFakePath(r.URL.Path)]
	switch r.Method {
	case "PROPFIND":
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		root, err := strictPrincipalSearchFakeParse(body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.servePropfind(w, r, resource, root)
	case "MKCOL":
		f.serveMKCOL(w, r)
	case "PUT":
		f.servePUT(w, r, body)
	case "ACL":
		f.serveACL(w, r, body)
	case "MOVE":
		f.serveMOVE(w, r)
	case http.MethodGet:
		f.serveGET(w, r)
	case http.MethodDelete:
		f.serveDELETE(w, r)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
