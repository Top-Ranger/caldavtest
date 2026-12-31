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

type strictACLRestrictionFakePrivilege struct {
	space string
	local string
}

type strictACLRestrictionFakeACE struct {
	principal  string
	choice     string
	grant      bool
	privileges []strictACLRestrictionFakePrivilege
	protected  bool
	inherited  string
	invert     bool
}

type strictACLRestrictionFakeResource struct {
	path        string
	collection  bool
	principal   bool
	body        []byte
	acl         []strictACLRestrictionFakeACE
	inheritRoot string
	dynamicRoot bool
}

type strictACLRestrictionFakeRequest struct {
	method      string
	path        string
	depth       string
	body        string
	contentType string
}

type strictACLRestrictionFake struct {
	mu                   sync.Mutex
	fault                string
	resources            map[string]*strictACLRestrictionFakeResource
	baseline             map[string]*strictACLRestrictionFakeResource
	requests             []strictACLRestrictionFakeRequest
	lastAdaptiveAccepted bool
}

func strictACLRestrictionFakePath(value string) string {
	if value == "" {
		return "/"
	}
	if parsed, err := url.Parse(value); err == nil && parsed.IsAbs() {
		value = parsed.EscapedPath()
	}
	value = path.Clean("/" + strings.TrimPrefix(value, "/"))
	if value == "." {
		return "/"
	}
	return value
}

func strictACLRestrictionFakeParent(value string) string {
	return strictACLRestrictionFakePath(path.Dir(strictACLRestrictionFakePath(value)))
}

func strictACLRestrictionFakeCloneACE(ace strictACLRestrictionFakeACE) strictACLRestrictionFakeACE {
	ace.privileges = append([]strictACLRestrictionFakePrivilege(nil), ace.privileges...)
	return ace
}

func strictACLRestrictionFakeCloneACL(acl []strictACLRestrictionFakeACE) []strictACLRestrictionFakeACE {
	clone := make([]strictACLRestrictionFakeACE, 0, len(acl))
	for _, ace := range acl {
		clone = append(clone, strictACLRestrictionFakeCloneACE(ace))
	}
	return clone
}

func strictACLRestrictionFakeCloneResources(resources map[string]*strictACLRestrictionFakeResource) map[string]*strictACLRestrictionFakeResource {
	clone := map[string]*strictACLRestrictionFakeResource{}
	for key, resource := range resources {
		copy := *resource
		if resource.body != nil {
			copy.body = append([]byte{}, resource.body...)
		}
		copy.acl = strictACLRestrictionFakeCloneACL(resource.acl)
		clone[key] = &copy
	}
	return clone
}

func strictACLRestrictionFakeBaselineACL(fault string) []strictACLRestrictionFakeACE {
	acl := []strictACLRestrictionFakeACE{
		{principal: "href:/principals/alice", choice: "<D:href>/principals/alice</D:href>", grant: true, privileges: []strictACLRestrictionFakePrivilege{{space: davNamespace, local: "read"}, {space: davNamespace, local: "read-acl"}, {space: davNamespace, local: "read-current-user-privilege-set"}, {space: davNamespace, local: "write-acl"}}},
		{principal: "property:" + davNamespace + " owner", choice: "<D:property><D:owner/></D:property>", grant: true, privileges: []strictACLRestrictionFakePrivilege{{space: davNamespace, local: "write"}}, protected: true},
	}
	if fault == "no-protected" {
		acl = acl[:1]
	}
	return acl
}

func newStrictACLRestrictionFake(fault string) *strictACLRestrictionFake {
	fake := &strictACLRestrictionFake{fault: fault, resources: map[string]*strictACLRestrictionFakeResource{}}
	for _, item := range []struct {
		path       string
		collection bool
		principal  bool
		body       string
	}{{"/", true, false, ""}, {"/home", true, false, ""}, {"/home/existing.txt", false, false, "existing"}, {"/principals/alice", false, true, ""}, {"/principals/bob", false, true, ""}} {
		fake.resources[item.path] = &strictACLRestrictionFakeResource{path: item.path, collection: item.collection, principal: item.principal, body: []byte(item.body), acl: strictACLRestrictionFakeBaselineACL(fault), dynamicRoot: item.collection}
	}
	fake.baseline = strictACLRestrictionFakeCloneResources(fake.resources)
	return fake
}

func strictACLRestrictionFakeRenderNode(node *strictPrincipalSearchFakeNode) string {
	if node == nil {
		return ""
	}
	prefix := "D"
	namespace := ""
	if node.name.Space != davNamespace {
		prefix = "X"
		namespace = ` xmlns:X="` + node.name.Space + `"`
	}
	var body strings.Builder
	body.WriteString("<" + prefix + ":" + node.name.Local + namespace + ">")
	for _, content := range node.content {
		if content.child == nil {
			body.WriteString(content.text)
		} else {
			body.WriteString(strictACLRestrictionFakeRenderNode(content.child))
		}
	}
	body.WriteString("</" + prefix + ":" + node.name.Local + ">")
	return body.String()
}

func strictACLRestrictionFakeParseACL(body []byte) ([]strictACLRestrictionFakeACE, error) {
	root, err := strictPrincipalSearchFakeParse(body)
	if err != nil {
		return nil, err
	}
	if root.name.Space != davNamespace || root.name.Local != "acl" {
		return nil, fmt.Errorf("wrong ACL root")
	}
	aces := []strictACLRestrictionFakeACE{}
	for _, content := range root.content {
		node := content.child
		if node == nil || node.name.Space != davNamespace || node.name.Local != "ace" {
			return nil, fmt.Errorf("unexpected ACL content")
		}
		principal := strictPrincipalSearchFakeFirst(node, davNamespace, "principal")
		invert := false
		if principal == nil {
			wrapper := strictPrincipalSearchFakeFirst(node, davNamespace, "invert")
			if wrapper == nil {
				return nil, fmt.Errorf("missing principal")
			}
			invert = true
			principal = strictPrincipalSearchFakeFirst(wrapper, davNamespace, "principal")
		}
		if principal == nil || len(principal.content) != 1 || principal.content[0].child == nil {
			return nil, fmt.Errorf("invalid principal")
		}
		choiceNode := principal.content[0].child
		choice := strictACLRestrictionFakeRenderNode(choiceNode)
		principalKey := ""
		switch {
		case choiceNode.name.Space == davNamespace && choiceNode.name.Local == "href":
			principalKey = "href:" + strictACLRestrictionFakePath(strictPrincipalSearchFakeText(choiceNode))
		case choiceNode.name.Space == davNamespace && choiceNode.name.Local == "property":
			principalKey = "property:"
			if len(choiceNode.content) == 1 && choiceNode.content[0].child != nil {
				identified := choiceNode.content[0].child
				principalKey += identified.name.Space + " " + identified.name.Local
			}
		default:
			principalKey = "pseudo:" + choiceNode.name.Local
		}
		clause := strictPrincipalSearchFakeFirst(node, davNamespace, "grant")
		grant := true
		if clause == nil {
			clause = strictPrincipalSearchFakeFirst(node, davNamespace, "deny")
			grant = false
		}
		if clause == nil {
			return nil, fmt.Errorf("missing grant or deny")
		}
		ace := strictACLRestrictionFakeACE{principal: principalKey, choice: choice, grant: grant, invert: invert, protected: strictPrincipalSearchFakeFirst(node, davNamespace, "protected") != nil}
		if inherited := strictPrincipalSearchFakeFirst(node, davNamespace, "inherited"); inherited != nil {
			ace.inherited = strictACLRestrictionFakePath(strictPrincipalSearchFakeText(inherited))
		}
		for _, privilegeContent := range clause.content {
			wrapper := privilegeContent.child
			if wrapper == nil || wrapper.name.Space != davNamespace || wrapper.name.Local != "privilege" || len(wrapper.content) != 1 || wrapper.content[0].child == nil {
				return nil, fmt.Errorf("invalid privilege wrapper")
			}
			privilege := wrapper.content[0].child
			ace.privileges = append(ace.privileges, strictACLRestrictionFakePrivilege{space: privilege.name.Space, local: privilege.name.Local})
		}
		if len(ace.privileges) == 0 {
			return nil, fmt.Errorf("empty grant or deny")
		}
		aces = append(aces, ace)
	}
	return aces, nil
}

func strictACLRestrictionFakeRenderACL(acl []strictACLRestrictionFakeACE, absolute func(string) string) string {
	var body strings.Builder
	body.WriteString(`<D:acl xmlns:D="DAV:">`)
	for _, ace := range acl {
		body.WriteString(`<D:ace>`)
		choice := ace.choice
		if strings.HasPrefix(ace.principal, "href:") {
			choice = "<D:href>" + absolute(strings.TrimPrefix(ace.principal, "href:")) + "</D:href>"
		}
		principal := "<D:principal>" + choice + "</D:principal>"
		if ace.invert {
			body.WriteString("<D:invert>" + principal + "</D:invert>")
		} else {
			body.WriteString(principal)
		}
		clause := "deny"
		if ace.grant {
			clause = "grant"
		}
		body.WriteString("<D:" + clause + ">")
		for _, privilege := range ace.privileges {
			body.WriteString("<D:privilege>")
			if privilege.space == davNamespace {
				body.WriteString("<D:" + privilege.local + "/>")
			} else {
				body.WriteString(`<X:` + privilege.local + ` xmlns:X="` + privilege.space + `"/>`)
			}
			body.WriteString("</D:privilege>")
		}
		body.WriteString("</D:" + clause + ">")
		if ace.protected {
			body.WriteString("<D:protected/>")
		}
		if ace.inherited != "" {
			body.WriteString("<D:inherited><D:href>" + absolute(ace.inherited) + "</D:href></D:inherited>")
		}
		body.WriteString("</D:ace>")
	}
	body.WriteString("</D:acl>")
	return body.String()
}

func strictACLRestrictionFakeSupported(fault string) string {
	abstract := "<D:abstract/>"
	if fault == "no-abstract-tree" {
		abstract = ""
	}
	entry := func(name, marker, children string) string {
		return `<D:supported-privilege><D:privilege><D:` + name + `/></D:privilege>` + marker + `<D:description xml:lang="en">` + name + `</D:description>` + children + `</D:supported-privilege>`
	}
	writeChildren := entry("bind", "", "") + entry("unbind", "", "") + entry("write-properties", "", "") + entry("write-content", "", "")
	children := entry("read", "", "") + entry("write", "", writeChildren) + entry("read-acl", "", "") + entry("read-current-user-privilege-set", "", "") + entry("write-acl", "", "")
	return `<D:supported-privilege-set xmlns:D="DAV:">` + entry("all", abstract, children) + `</D:supported-privilege-set>`
}

func strictACLRestrictionFakeAdaptiveAccepted(fault string) bool {
	return fault == "adaptive-accepted" || fault == "adaptive-accepted-reset-refused"
}

func strictACLRestrictionFakeInheritedAccepted(fault string) bool {
	return fault == "inherited-accepted" || fault == "inherited-current-extra"
}

func strictACLRestrictionFakeRestrictions(fault string) (bool, bool, bool, string) {
	grantOnly := fault == "grant-only"
	noInvert := fault != "no-restrictions"
	denyBefore := fault != "no-restrictions"
	required := "/principals/alice"
	if fault == "no-restrictions" || fault == "no-required" {
		required = ""
	}
	return grantOnly, noInvert, denyBefore, required
}

func strictACLRestrictionFakeRenderRestrictions(fault string) string {
	grantOnly, noInvert, denyBefore, required := strictACLRestrictionFakeRestrictions(fault)
	value := `<D:acl-restrictions xmlns:D="DAV:">`
	if grantOnly {
		value += "<D:grant-only/>"
	}
	if noInvert {
		value += "<D:no-invert/>"
	}
	if denyBefore {
		value += "<D:deny-before-grant/>"
	}
	if required != "" {
		value += "<D:required-principal><D:href>" + required + "</D:href></D:required-principal>"
	}
	return value + "</D:acl-restrictions>"
}

func strictACLRestrictionFakeExpansion(privilege strictACLRestrictionFakePrivilege) map[string]bool {
	values := map[string]bool{privilege.space + " " + privilege.local: true}
	if privilege.space == davNamespace && privilege.local == "all" {
		for _, local := range []string{"read", "write", "bind", "unbind", "write-properties", "write-content", "read-acl", "read-current-user-privilege-set", "write-acl"} {
			values[davNamespace+" "+local] = true
		}
	}
	if privilege.space == davNamespace && privilege.local == "write" {
		for _, local := range []string{"bind", "unbind", "write-properties", "write-content"} {
			values[davNamespace+" "+local] = true
		}
	}
	return values
}

func strictACLRestrictionFakeMatch(resource *strictACLRestrictionFakeResource, ace strictACLRestrictionFakeACE, user string) bool {
	matched := false
	switch {
	case ace.principal == "href:/principals/"+user:
		matched = true
	case ace.principal == "pseudo:all":
		matched = true
	case ace.principal == "pseudo:authenticated":
		matched = true
	case ace.principal == "pseudo:unauthenticated":
		matched = false
	case ace.principal == "property:"+davNamespace+" owner":
		matched = user == "alice"
	case ace.principal == "pseudo:self":
		matched = resource.principal && resource.path == "/principals/"+user
	}
	if ace.invert {
		return !matched
	}
	return matched
}

func strictACLRestrictionFakeEval(resource *strictACLRestrictionFakeResource, user, privilege string) bool {
	granted := map[string]bool{}
	required := davNamespace + " " + privilege
	for _, ace := range resource.acl {
		if !strictACLRestrictionFakeMatch(resource, ace, user) {
			continue
		}
		expanded := map[string]bool{}
		for _, item := range ace.privileges {
			for key := range strictACLRestrictionFakeExpansion(item) {
				expanded[key] = true
			}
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
		if expanded[required] && !granted[required] {
			return false
		}
	}
	return false
}

func strictACLRestrictionFakeCurrent(resource *strictACLRestrictionFakeResource, user string) []string {
	values := []string{}
	for _, privilege := range []string{"bind", "read", "read-acl", "read-current-user-privilege-set", "unbind", "write", "write-acl", "write-content", "write-properties"} {
		if strictACLRestrictionFakeEval(resource, user, privilege) {
			values = append(values, privilege)
		}
	}
	sort.Strings(values)
	return values
}

func strictACLRestrictionFakeSignature(ace strictACLRestrictionFakeACE) string {
	var body strings.Builder
	body.WriteString(ace.principal)
	body.WriteString(fmt.Sprintf(" invert=%v grant=%v", ace.invert, ace.grant))
	for _, privilege := range ace.privileges {
		body.WriteString(" " + privilege.space + " " + privilege.local)
	}
	return body.String()
}

func strictACLRestrictionFakeSameDirect(left, right []strictACLRestrictionFakeACE) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if strictACLRestrictionFakeSignature(left[index]) != strictACLRestrictionFakeSignature(right[index]) {
			return false
		}
	}
	return true
}

func strictACLRestrictionFakeDirect(acl []strictACLRestrictionFakeACE) []strictACLRestrictionFakeACE {
	direct := []strictACLRestrictionFakeACE{}
	for _, ace := range acl {
		if !ace.protected && ace.inherited == "" {
			direct = append(direct, ace)
		}
	}
	return direct
}

func strictACLRestrictionFakePreserved(acl []strictACLRestrictionFakeACE) []strictACLRestrictionFakeACE {
	preserved := []strictACLRestrictionFakeACE{}
	for _, ace := range acl {
		if ace.protected || ace.inherited != "" {
			preserved = append(preserved, ace)
		}
	}
	return preserved
}

func strictACLRestrictionFakeConflict(resource *strictACLRestrictionFakeResource, incoming []strictACLRestrictionFakeACE, inherited bool) bool {
	for _, existing := range resource.acl {
		if inherited && existing.inherited == "" || !inherited && !existing.protected {
			continue
		}
		for _, candidate := range incoming {
			if candidate.principal != existing.principal || candidate.grant == existing.grant {
				continue
			}
			for _, left := range candidate.privileges {
				leftClosure := strictACLRestrictionFakeExpansion(left)
				for _, right := range existing.privileges {
					for key := range strictACLRestrictionFakeExpansion(right) {
						if leftClosure[key] {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

func strictACLRestrictionFakePrecondition(fake *strictACLRestrictionFake, resource *strictACLRestrictionFakeResource, incoming []strictACLRestrictionFakeACE) string {
	supported := map[string]bool{}
	for _, local := range []string{"all", "read", "write", "bind", "unbind", "write-properties", "write-content", "read-acl", "read-current-user-privilege-set", "write-acl"} {
		supported[davNamespace+" "+local] = true
	}
	for _, ace := range incoming {
		for _, privilege := range ace.privileges {
			key := privilege.space + " " + privilege.local
			if !supported[key] {
				return "not-supported-privilege"
			}
			if privilege.space == davNamespace && privilege.local == "all" && fake.fault != "no-abstract-tree" {
				return "no-abstract"
			}
		}
		if strings.HasPrefix(ace.principal, "href:") {
			principal := fake.resources[strings.TrimPrefix(ace.principal, "href:")]
			if principal == nil || !principal.principal {
				return "recognized-principal"
			}
		}
	}
	grantOnly, noInvert, denyBefore, required := strictACLRestrictionFakeRestrictions(fake.fault)
	seenGrant := false
	seen := map[string]bool{}
	for _, ace := range incoming {
		if noInvert && ace.invert {
			return "no-invert"
		}
		if grantOnly && !ace.grant {
			return "grant-only"
		}
		if denyBefore {
			if ace.grant {
				seenGrant = true
			} else if seenGrant {
				return "deny-before-grant"
			}
		}
		signature := strictACLRestrictionFakeSignature(ace)
		if seen[signature] && !strictACLRestrictionFakeAdaptiveAccepted(fake.fault) {
			return "no-ace-conflict"
		}
		seen[signature] = true
		if ace.principal == "pseudo:unauthenticated" && !strictACLRestrictionFakeAdaptiveAccepted(fake.fault) {
			return "allowed-principal"
		}
	}
	result := append(strictACLRestrictionFakeCloneACL(incoming), strictACLRestrictionFakePreserved(resource.acl)...)
	if required != "" {
		found := false
		for _, ace := range result {
			if !ace.invert && ace.principal == "href:"+required {
				found = true
				break
			}
		}
		if !found {
			return "missing-required-principal"
		}
	}
	if strictACLRestrictionFakeConflict(resource, incoming, false) {
		return "no-protected-ace-conflict"
	}
	if strictACLRestrictionFakeConflict(resource, incoming, true) && !strictACLRestrictionFakeInheritedAccepted(fake.fault) {
		return "no-inherited-ace-conflict"
	}
	baselineDirect := len(strictACLRestrictionFakeDirect(resource.acl))
	if len(incoming)-baselineDirect >= 3 && !strictACLRestrictionFakeAdaptiveAccepted(fake.fault) {
		return "limited-number-of-aces"
	}
	return ""
}

func strictACLRestrictionFakeInherited(parent *strictACLRestrictionFakeResource) []strictACLRestrictionFakeACE {
	inherited := []strictACLRestrictionFakeACE{}
	for _, ace := range strictACLRestrictionFakeDirect(parent.acl) {
		ace.inherited = parent.path
		inherited = append(inherited, ace)
	}
	return inherited
}

func strictACLRestrictionFakeUpdateChildren(fake *strictACLRestrictionFake, parent *strictACLRestrictionFakeResource) {
	if fake.fault == "no-inheritance" {
		return
	}
	for _, child := range fake.resources {
		if child.inheritRoot != parent.path {
			continue
		}
		acl := []strictACLRestrictionFakeACE{}
		for _, ace := range child.acl {
			if ace.inherited == "" {
				acl = append(acl, ace)
			}
		}
		child.acl = append(acl, strictACLRestrictionFakeInherited(parent)...)
	}
}

func strictACLRestrictionFakeError(w http.ResponseWriter, name string, fault string) {
	status := http.StatusForbidden
	if fault == "status-409" {
		status = http.StatusConflict
	}
	if fault == "malformed-error" {
		w.WriteHeader(status)
		_, _ = w.Write([]byte("<D:error>"))
		return
	}
	w.WriteHeader(status)
	if fault == "wrong-root" {
		_, _ = w.Write([]byte(`<D:multistatus xmlns:D="DAV:"></D:multistatus>`))
		return
	}
	body := `<D:error xmlns:D="DAV:">`
	if fault != "missing-error" {
		body += "<D:" + name + ">"
		if fault == "descriptive-error" {
			body += "<X:description xmlns:X=\"urn:example\">details</X:description>"
		}
		body += "</D:" + name + ">"
	}
	body += "</D:error>"
	_, _ = w.Write([]byte(body))
}

func strictACLRestrictionFakeOriginalACL(fake *strictACLRestrictionFake, path string) []strictACLRestrictionFakeACE {
	if baseline := fake.baseline[path]; baseline != nil {
		return baseline.acl
	}
	return strictACLRestrictionFakeBaselineACL(fake.fault)
}

func (f *strictACLRestrictionFake) serveACL(w http.ResponseWriter, r *http.Request, body []byte) {
	path := strictACLRestrictionFakePath(r.URL.Path)
	resource := f.resources[path]
	if resource == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	incoming, err := strictACLRestrictionFakeParseACL(body)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	precondition := strictACLRestrictionFakePrecondition(f, resource, incoming)
	if f.fault == "wrong-precondition" && precondition == "not-supported-privilege" {
		precondition = "no-abstract"
	}
	if f.fault == "inherited-wrong-error" && precondition == "no-inherited-ace-conflict" {
		precondition = "no-protected-ace-conflict"
	}
	if f.fault == "limit-wrong-error" && precondition == "limited-number-of-aces" {
		precondition = "no-ace-conflict"
	}
	if f.fault == "accept-not-supported" && precondition == "not-supported-privilege" || f.fault == "protected-accepted" && precondition == "no-protected-ace-conflict" || strictACLRestrictionFakeInheritedAccepted(f.fault) && precondition == "no-inherited-ace-conflict" || strictACLRestrictionFakeAdaptiveAccepted(f.fault) && (precondition == "no-ace-conflict" || precondition == "allowed-principal" || precondition == "limited-number-of-aces") {
		precondition = ""
	}
	if f.fault == "all-controls-refused" && precondition == "" {
		precondition = "no-ace-conflict"
	}
	if (f.fault == "reset-refused" || f.fault == "adaptive-accepted-reset-refused") && precondition == "" && f.lastAdaptiveAccepted && strictACLRestrictionFakeSameDirect(incoming, strictACLRestrictionFakeDirect(strictACLRestrictionFakeOriginalACL(f, path))) {
		precondition = "no-ace-conflict"
	}
	if f.fault == "status-500" && precondition == "not-supported-privilege" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	if precondition != "" {
		if f.fault == "mutation-on-reject" && precondition == "not-supported-privilege" || f.fault == "adaptive-mutation" && precondition == "no-ace-conflict" {
			resource.acl = append(strictACLRestrictionFakeCloneACL(incoming), strictACLRestrictionFakePreserved(resource.acl)...)
		}
		if f.fault == "sentinel-mutation" && precondition == "not-supported-privilege" {
			for _, candidate := range f.resources {
				if strings.HasPrefix(candidate.path, path+"/") {
					candidate.body = []byte("mutated")
				}
			}
		}
		if f.fault == "member-mutation" && precondition == "not-supported-privilege" {
			extra := path + "/extra.txt"
			f.resources[extra] = &strictACLRestrictionFakeResource{path: extra, body: []byte("extra"), acl: strictACLRestrictionFakeBaselineACL(f.fault)}
		}
		strictACLRestrictionFakeError(w, precondition, f.fault)
		return
	}
	resource.acl = append(strictACLRestrictionFakeCloneACL(incoming), strictACLRestrictionFakePreserved(resource.acl)...)
	if resource.dynamicRoot {
		strictACLRestrictionFakeUpdateChildren(f, resource)
	}
	f.lastAdaptiveAccepted = strictACLRestrictionFakeAdaptiveAccepted(f.fault) && len(incoming) > len(strictACLRestrictionFakeDirect(strictACLRestrictionFakeOriginalACL(f, path)))
	w.WriteHeader(http.StatusOK)
}

func (f *strictACLRestrictionFake) property(resource *strictACLRestrictionFakeResource, local, user string, absolute func(string) string) (string, int) {
	switch local {
	case "supported-privilege-set":
		return strictACLRestrictionFakeSupported(f.fault), http.StatusOK
	case "acl":
		return strictACLRestrictionFakeRenderACL(resource.acl, absolute), http.StatusOK
	case "acl-restrictions":
		return strictACLRestrictionFakeRenderRestrictions(f.fault), http.StatusOK
	case "owner":
		return `<D:owner xmlns:D="DAV:"><D:href>` + absolute("/principals/alice") + `</D:href></D:owner>`, http.StatusOK
	case "group":
		return `<D:group xmlns:D="DAV:"/>`, http.StatusOK
	case "resourcetype":
		value := `<D:resourcetype xmlns:D="DAV:">`
		if resource.collection {
			value += "<D:collection/>"
		}
		if resource.principal {
			value += "<D:principal/>"
		}
		return value + "</D:resourcetype>", http.StatusOK
	case "inherited-acl-set":
		value := `<D:inherited-acl-set xmlns:D="DAV:">`
		if resource.inheritRoot != "" {
			value += "<D:href>" + absolute(resource.inheritRoot) + "</D:href>"
		}
		return value + "</D:inherited-acl-set>", http.StatusOK
	case "current-user-privilege-set":
		value := `<D:current-user-privilege-set xmlns:D="DAV:">`
		for _, privilege := range strictACLRestrictionFakeCurrent(resource, user) {
			value += "<D:privilege><D:" + privilege + "/></D:privilege>"
		}
		if f.fault == "inherited-current-extra" {
			value += "<D:privilege><D:write-acl/></D:privilege>"
		}
		return value + "</D:current-user-privilege-set>", http.StatusOK
	case "current-user-principal":
		return `<D:current-user-principal xmlns:D="DAV:"><D:href>` + absolute("/principals/"+user) + `</D:href></D:current-user-principal>`, http.StatusOK
	case "principal-URL":
		return `<D:principal-URL xmlns:D="DAV:"><D:href>` + absolute(resource.path) + `</D:href></D:principal-URL>`, http.StatusOK
	case "group-membership":
		return `<D:group-membership xmlns:D="DAV:"/>`, http.StatusOK
	}
	return `<D:` + local + ` xmlns:D="DAV:"/>`, http.StatusNotFound
}

func (f *strictACLRestrictionFake) servePropfind(w http.ResponseWriter, r *http.Request, resource *strictACLRestrictionFakeResource, root *strictPrincipalSearchFakeNode) {
	requested := strictACEvaluationFakeRequested(root)
	absolute := func(value string) string {
		if f.fault == "relative-hrefs" {
			return value
		}
		return "http://" + r.Host + value
	}
	resources := []*strictACLRestrictionFakeResource{resource}
	if r.Header.Get("Depth") == "1" && resource.collection {
		paths := []string{}
		for candidate := range f.resources {
			if candidate != resource.path && strictACLRestrictionFakeParent(candidate) == resource.path {
				paths = append(paths, candidate)
			}
		}
		sort.Strings(paths)
		for _, candidate := range paths {
			resources = append(resources, f.resources[candidate])
		}
	}
	var body strings.Builder
	body.WriteString(`<D:multistatus xmlns:D="DAV:">`)
	for _, item := range resources {
		body.WriteString("<D:response><D:href>" + absolute(item.path) + "</D:href>")
		for _, local := range requested {
			value, code := f.property(item, local, strictACLRestrictionFakeUser(r), absolute)
			body.WriteString("<D:propstat><D:prop>" + value + "</D:prop><D:status>" + fmt.Sprintf("HTTP/1.1 %d %s", code, http.StatusText(code)) + "</D:status></D:propstat>")
		}
		body.WriteString("</D:response>")
	}
	body.WriteString("</D:multistatus>")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = w.Write([]byte(body.String()))
}

func strictACLRestrictionFakeUser(r *http.Request) string {
	user, _, _ := r.BasicAuth()
	if user == "" {
		return "alice"
	}
	return user
}

func (f *strictACLRestrictionFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	user := strictACLRestrictionFakeUser(r)
	if user != "alice" && user != "bob" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	f.requests = append(f.requests, strictACLRestrictionFakeRequest{method: r.Method, path: r.URL.Path, depth: r.Header.Get("Depth"), body: string(body), contentType: r.Header.Get("Content-Type")})
	path := strictACLRestrictionFakePath(r.URL.Path)
	resource := f.resources[path]
	switch r.Method {
	case "PROPFIND":
		if f.fault == "home-refused" && path == "/home" && r.Header.Get("Depth") == "1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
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
		if resource != nil {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if f.fault == "mkcol-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		parent := f.resources[strictACLRestrictionFakeParent(path)]
		if parent == nil || !parent.collection {
			w.WriteHeader(http.StatusConflict)
			return
		}
		created := &strictACLRestrictionFakeResource{path: path, collection: true, acl: strictACLRestrictionFakeBaselineACL(f.fault), dynamicRoot: true}
		if parent.path != "/" && parent.path != "/home" {
			created.inheritRoot = parent.path
			if f.fault == "copied-inheritance" {
				created.acl = append(created.acl, strictACLRestrictionFakeDirect(parent.acl)...)
			} else if f.fault != "no-inheritance" {
				created.acl = append(created.acl, strictACLRestrictionFakeInherited(parent)...)
			}
		}
		f.resources[path] = created
		w.WriteHeader(http.StatusCreated)
	case "PUT":
		if f.fault == "put-refused" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		parent := f.resources[strictACLRestrictionFakeParent(path)]
		if parent == nil || !parent.collection {
			w.WriteHeader(http.StatusConflict)
			return
		}
		f.resources[path] = &strictACLRestrictionFakeResource{path: path, body: append([]byte(nil), body...), acl: strictACLRestrictionFakeBaselineACL(f.fault)}
		w.WriteHeader(http.StatusCreated)
	case "ACL":
		f.serveACL(w, r, body)
	case http.MethodGet:
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if user == "bob" && !strictACLRestrictionFakeEval(resource, user, "read") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`<D:error xmlns:D="DAV:"><D:need-privileges><D:resource><D:href>` + r.URL.Path + `</D:href><D:privilege><D:read/></D:privilege></D:resource></D:need-privileges></D:error>`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(resource.body)
	case http.MethodDelete:
		if f.fault == "cleanup-refused" && f.baseline[path] == nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if resource == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		for candidate := range f.resources {
			if candidate == path || strings.HasPrefix(candidate, strings.TrimRight(path, "/")+"/") {
				delete(f.resources, candidate)
			}
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func strictACLRestrictionFakeReset(fake *strictACLRestrictionFake) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fake.resources = strictACLRestrictionFakeCloneResources(fake.baseline)
}

func strictACLRestrictionFakeClean(t *testing.T, fake *strictACLRestrictionFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if !reflect.DeepEqual(fake.resources, fake.baseline) {
		t.Errorf("fake resource baseline differs")
	}
}

func strictACLRestrictionFakeCounters(fake *strictACLRestrictionFake) map[string]int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	counts := map[string]int{}
	for _, request := range fake.requests {
		counts[request.method]++
		counts["total"]++
	}
	return counts
}
