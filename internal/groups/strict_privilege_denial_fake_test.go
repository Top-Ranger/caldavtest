package groups

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
)

type strictPrivilegeFakeACE struct {
	principal  string
	grant      bool
	privileges []string
}

type strictPrivilegeFakeResource struct {
	body           string
	color          string
	collection     bool
	principal      bool
	history        bool
	version        bool
	activity       bool
	workspace      bool
	profile        string
	owner          string
	acl            []strictPrivilegeFakeACE
	locks          map[string]string
	reportLinks    []string
	checkedIn      string
	checkedOut     string
	versionHistory string
	versionConfig  string
	versions       []string
	rootVersion    string
	mergeSet       []string
}

type strictPrivilegeFakeViolation struct {
	path      string
	privilege string
}

type strictPrivilegeFakeExchange struct {
	user   string
	method string
	path   string
	body   []byte
	header http.Header
}

type strictPrivilegeFakeOptions struct {
	relative           bool
	hide404            bool
	allViolations      bool
	abstractPrivileges bool
	noClass2           bool
	noReports          bool
	noDeltaV           bool
	noWorkspace        bool
	noActivity         bool
	noMerge            bool
	noBaseline         bool
	grantOnly          bool
	fault              string
	profileFaultName   string
	profileFault       string
	errorStatus        int
}

type strictPrivilegeFake struct {
	mu           sync.Mutex
	objects      map[string]*strictPrivilegeFakeResource
	requests     []string
	exchanges    []strictPrivilegeFakeExchange
	options      strictPrivilegeFakeOptions
	lockCalls    int
	historyCalls int
}

var strictPrivilegeFakePrivilegeNames = []string{
	"read", "write", "unlock", "bind", "unbind", "write-properties", "write-content",
	"read-acl", "read-current-user-privilege-set", "write-acl",
}

func strictPrivilegeFakeEscape(value string) string {
	var builder strings.Builder
	_ = xml.EscapeText(&builder, []byte(value))
	return builder.String()
}

func strictPrivilegeFakeHref(r *http.Request, fake *strictPrivilegeFake, path string) string {
	if fake.options.relative {
		return path
	}
	return "http://" + r.Host + path
}

func strictPrivilegeFakeHrefs(values []string) string {
	var builder strings.Builder
	for _, value := range values {
		builder.WriteString("<D:href>")
		builder.WriteString(strictPrivilegeFakeEscape(value))
		builder.WriteString("</D:href>")
	}
	return builder.String()
}

func strictPrivilegeFakeParent(path string) string {
	trimmed := strings.TrimSuffix(path, "/")
	index := strings.LastIndex(trimmed, "/")
	if index <= 0 {
		return "/"
	}
	return trimmed[:index]
}

func strictPrivilegeFakeDirectChild(path, parent string) bool {
	if path == parent || !strings.HasPrefix(path, strings.TrimSuffix(parent, "/")+"/") {
		return false
	}
	return !strings.Contains(strings.TrimPrefix(path, strings.TrimSuffix(parent, "/")+"/"), "/")
}

func strictPrivilegeFakeProfilePath(path string) string {
	for _, segment := range strings.Split(path, "/") {
		if index := strings.Index(segment, "-privilege-denial-"); index >= 0 {
			return segment[index+len("-privilege-denial-"):]
		}
	}
	return ""
}

func strictPrivilegeFakeBaselineACL(fake *strictPrivilegeFake, owner string) []strictPrivilegeFakeACE {
	privileges := append([]string(nil), strictPrivilegeFakePrivilegeNames...)
	if fake.options.abstractPrivileges {
		privileges = []string{"read", "write", "unlock"}
	}
	return []strictPrivilegeFakeACE{{principal: owner, grant: true, privileges: privileges}}
}

func strictPrivilegeFakeNewResource(fake *strictPrivilegeFake, profile, owner string, collection bool) *strictPrivilegeFakeResource {
	return &strictPrivilegeFakeResource{
		profile: profile, owner: owner, collection: collection,
		acl: strictPrivilegeFakeBaselineACL(fake, owner), locks: map[string]string{},
	}
}

func newStrictPrivilegeFake(options strictPrivilegeFakeOptions) *strictPrivilegeFake {
	if options.errorStatus == 0 {
		options.errorStatus = http.StatusForbidden
	}
	fake := &strictPrivilegeFake{options: options, objects: map[string]*strictPrivilegeFakeResource{}}
	root := strictPrivilegeFakeNewResource(fake, "", "/principals/alice/", true)
	root.acl = append(root.acl, strictPrivilegeFakeACE{principal: "all", grant: true, privileges: []string{"read"}})
	home := strictPrivilegeFakeNewResource(fake, "", "/principals/alice/", true)
	original := strictPrivilegeFakeNewResource(fake, "", "/principals/alice/", false)
	original.body = "original"
	original.color = "original"
	alice := strictPrivilegeFakeNewResource(fake, "", "/principals/alice/", false)
	alice.principal = true
	bob := strictPrivilegeFakeNewResource(fake, "", "/principals/bob/", false)
	bob.principal = true
	fake.objects["/"] = root
	fake.objects["/home/"] = home
	fake.objects["/home/original.txt"] = original
	fake.objects["/principals/alice/"] = alice
	fake.objects["/principals/bob/"] = bob
	return fake
}

func strictPrivilegeFakeUser(r *http.Request) string {
	user, _, ok := r.BasicAuth()
	if !ok || user != "alice" && user != "bob" {
		return ""
	}
	return user
}

func strictPrivilegeFakePrincipal(user string) string {
	return "/principals/" + user + "/"
}

func strictPrivilegeFakeSamePrincipal(left, right string) bool {
	return strings.TrimSuffix(strictHrefPath(left), "/") == strings.TrimSuffix(strictHrefPath(right), "/")
}

func strictPrivilegeFakeExpansion(fake *strictPrivilegeFake, privilege string) map[string]bool {
	values := map[string]bool{privilege: true}
	switch privilege {
	case "all":
		for _, local := range strictPrivilegeFakePrivilegeNames {
			values[local] = true
		}
		values["all"] = true
	case "read":
		if fake.options.abstractPrivileges {
			values["read-acl"] = true
			values["read-current-user-privilege-set"] = true
		}
	case "write":
		for _, local := range []string{"bind", "unbind", "write-properties", "write-content"} {
			values[local] = true
		}
		if fake.options.abstractPrivileges {
			values["write-acl"] = true
		}
	}
	return values
}

func strictPrivilegeFakeMatch(ace strictPrivilegeFakeACE, user string) bool {
	if ace.principal == "all" || ace.principal == "authenticated" {
		return true
	}
	return strictPrivilegeFakeSamePrincipal(ace.principal, strictPrivilegeFakePrincipal(user))
}

func strictPrivilegeFakeEval(fake *strictPrivilegeFake, resource *strictPrivilegeFakeResource, user, privilege string) bool {
	granted := map[string]bool{}
	for _, ace := range resource.acl {
		if !strictPrivilegeFakeMatch(ace, user) {
			continue
		}
		expanded := map[string]bool{}
		for _, value := range ace.privileges {
			for key := range strictPrivilegeFakeExpansion(fake, value) {
				expanded[key] = true
			}
		}
		if ace.grant {
			for key := range expanded {
				granted[key] = true
			}
			if granted[privilege] {
				return true
			}
			continue
		}
		if expanded[privilege] && !granted[privilege] {
			return false
		}
	}
	return false
}

func strictPrivilegeFakeSupported(fake *strictPrivilegeFake) string {
	entry := func(name, marker, children string) string {
		return `<D:supported-privilege><D:privilege><D:` + name + `/></D:privilege>` + marker + `<D:description xml:lang="en">` + name + `</D:description>` + children + `</D:supported-privilege>`
	}
	if fake.options.abstractPrivileges {
		readChildren := entry("read-acl", "<D:abstract/>", "") + entry("read-current-user-privilege-set", "<D:abstract/>", "")
		read := entry("read", "", readChildren)
		writeChildren := entry("write-acl", "<D:abstract/>", "") + entry("bind", "", "") + entry("unbind", "", "") + entry("write-properties", "", "") + entry("write-content", "", "")
		write := entry("write", "", writeChildren)
		return `<D:supported-privilege-set xmlns:D="DAV:">` + entry("all", "<D:abstract/>", read+write+entry("unlock", "", "")) + `</D:supported-privilege-set>`
	}
	writeChildren := entry("bind", "", "") + entry("unbind", "", "") + entry("write-properties", "", "") + entry("write-content", "", "")
	write := entry("write", "", writeChildren)
	children := entry("read", "", "") + write + entry("read-acl", "", "") + entry("read-current-user-privilege-set", "", "") + entry("write-acl", "", "") + entry("unlock", "", "")
	return `<D:supported-privilege-set xmlns:D="DAV:">` + entry("all", "<D:abstract/>", children) + `</D:supported-privilege-set>`
}

func strictPrivilegeFakeRenderACL(fake *strictPrivilegeFake, r *http.Request, resource *strictPrivilegeFakeResource) string {
	var builder strings.Builder
	builder.WriteString(`<D:acl xmlns:D="DAV:">`)
	for _, ace := range resource.acl {
		builder.WriteString(`<D:ace><D:principal>`)
		if ace.principal == "all" || ace.principal == "authenticated" {
			builder.WriteString(`<D:` + ace.principal + `/>`)
		} else {
			builder.WriteString(`<D:href>` + strictPrivilegeFakeEscape(strictPrivilegeFakeHref(r, fake, ace.principal)) + `</D:href>`)
		}
		builder.WriteString(`</D:principal>`)
		if ace.grant {
			builder.WriteString(`<D:grant>`)
		} else {
			builder.WriteString(`<D:deny>`)
		}
		for _, privilege := range ace.privileges {
			builder.WriteString(`<D:privilege><D:` + privilege + `/></D:privilege>`)
		}
		if ace.grant {
			builder.WriteString(`</D:grant>`)
		} else {
			builder.WriteString(`</D:deny>`)
		}
		builder.WriteString(`</D:ace>`)
	}
	builder.WriteString(`</D:acl>`)
	return builder.String()
}

func strictPrivilegeFakePrincipalPath(value string) string {
	value = strings.TrimSpace(value)
	if parsed, err := url.Parse(value); err == nil && parsed.IsAbs() && parsed.Host != "" {
		return parsed.EscapedPath()
	}
	if !strings.HasPrefix(value, "/") {
		return "/" + value
	}
	return value
}

func strictPrivilegeFakeParseACL(body []byte) ([]strictPrivilegeFakeACE, error) {
	root, err := strictParseXML(body)
	if err != nil {
		return nil, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "acl" {
		return nil, fmt.Errorf("invalid ACL root")
	}
	var result []strictPrivilegeFakeACE
	for _, node := range strictXMLChildren(root, davNamespace, "ace") {
		principal := strictXMLFirst(node, davNamespace, "principal")
		if principal == nil {
			return nil, fmt.Errorf("ACE omitted principal")
		}
		ace := strictPrivilegeFakeACE{}
		if href := strictXMLFirst(principal, davNamespace, "href"); href != nil {
			ace.principal = strictPrivilegeFakePrincipalPath(strictXMLText(href))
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

func strictPrivilegeFakeRequested(body []byte) map[string]bool {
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

func strictPrivilegeFakePropertyXML(local, value string, status int) string {
	if local == "color" || local == "report-link" {
		if status != http.StatusOK {
			return `<X:` + local + ` xmlns:X="` + testNamespace + `"/>`
		}
		return `<X:` + local + ` xmlns:X="` + testNamespace + `">` + value + `</X:` + local + `>`
	}
	if status != http.StatusOK {
		return `<D:` + local + ` xmlns:D="DAV:"/>`
	}
	if local == "color" {
		return `<D:color>` + strictPrivilegeFakeEscape(value) + `</D:color>`
	}
	return `<D:` + local + ` xmlns:D="DAV:">` + value + `</D:` + local + `>`
}

func strictPrivilegeFakeLockdiscovery(fake *strictPrivilegeFake, r *http.Request, resource *strictPrivilegeFakeResource) string {
	tokens := make([]string, 0, len(resource.locks))
	for token := range resource.locks {
		tokens = append(tokens, token)
	}
	sort.Strings(tokens)
	var builder strings.Builder
	for _, token := range tokens {
		builder.WriteString(`<D:activelock><D:locktype><D:write/></D:locktype><D:lockscope><D:exclusive/></D:lockscope><D:depth>0</D:depth><D:locktoken><D:href>`)
		builder.WriteString(strictPrivilegeFakeEscape(token))
		builder.WriteString(`</D:href></D:locktoken><D:lockroot><D:href>`)
		builder.WriteString(strictPrivilegeFakeEscape(strictPrivilegeFakeHref(r, fake, r.URL.EscapedPath())))
		builder.WriteString(`</D:href></D:lockroot><D:timeout>Second-300</D:timeout></D:activelock>`)
	}
	return builder.String()
}

func strictPrivilegeFakeProperty(fake *strictPrivilegeFake, r *http.Request, path string, resource *strictPrivilegeFakeResource, local, user string) (string, int) {
	href := func(value string) string { return strictPrivilegeFakeHref(r, fake, value) }
	single := func(value string) string { return strictPrivilegeFakeHrefs([]string{href(value)}) }
	switch local {
	case "resourcetype":
		if resource.principal {
			return "<D:principal/>", http.StatusOK
		}
		if resource.history {
			return "<D:version-history/>", http.StatusOK
		}
		if resource.activity {
			return "<D:activity/>", http.StatusOK
		}
		if resource.collection {
			return "<D:collection/>", http.StatusOK
		}
		return "", http.StatusOK
	case "supported-privilege-set":
		rendered := strictPrivilegeFakeSupported(fake)
		inner := strings.TrimSuffix(strings.TrimPrefix(rendered, `<D:supported-privilege-set xmlns:D="DAV:">`), `</D:supported-privilege-set>`)
		return inner, http.StatusOK
	case "acl":
		rendered := strictPrivilegeFakeRenderACL(fake, r, resource)
		inner := strings.TrimSuffix(strings.TrimPrefix(rendered, `<D:acl xmlns:D="DAV:">`), `</D:acl>`)
		return inner, http.StatusOK
	case "acl-restrictions":
		if fake.options.grantOnly {
			return "<D:grant-only/>", http.StatusOK
		}
		return "", http.StatusOK
	case "owner":
		return single(resource.owner), http.StatusOK
	case "group", "inherited-acl-set":
		return "", http.StatusNotFound
	case "current-user-principal":
		return single(strictPrivilegeFakePrincipal(user)), http.StatusOK
	case "current-user-privilege-set":
		var builder strings.Builder
		for _, privilege := range strictPrivilegeFakePrivilegeNames {
			if fake.options.abstractPrivileges && (privilege == "read-acl" || privilege == "read-current-user-privilege-set" || privilege == "write-acl") {
				continue
			}
			if strictPrivilegeFakeEval(fake, resource, user, privilege) {
				builder.WriteString(`<D:privilege><D:` + privilege + `/></D:privilege>`)
			}
		}
		return builder.String(), http.StatusOK
	case "color":
		if resource.color == "" {
			return "", http.StatusNotFound
		}
		return strictPrivilegeFakeEscape(resource.color), http.StatusOK
	case "report-link":
		if len(resource.reportLinks) == 0 {
			return "", http.StatusNotFound
		}
		values := make([]string, len(resource.reportLinks))
		for index, link := range resource.reportLinks {
			values[index] = href(link)
		}
		return strictPrivilegeFakeHrefs(values), http.StatusOK
	case "lockdiscovery":
		return strictPrivilegeFakeLockdiscovery(fake, r, resource), http.StatusOK
	case "checked-in":
		if resource.checkedIn == "" {
			return "", http.StatusNotFound
		}
		return single(resource.checkedIn), http.StatusOK
	case "checked-out":
		if resource.checkedOut == "" {
			return "", http.StatusNotFound
		}
		return single(resource.checkedOut), http.StatusOK
	case "version-history":
		if resource.versionHistory == "" {
			return "", http.StatusNotFound
		}
		return single(resource.versionHistory), http.StatusOK
	case "version-controlled-configuration":
		if resource.versionConfig == "" {
			return "", http.StatusNotFound
		}
		return single(resource.versionConfig), http.StatusOK
	case "workspace":
		if !resource.workspace {
			return "", http.StatusNotFound
		}
		return single(path), http.StatusOK
	case "activity":
		if !resource.activity {
			return "", http.StatusNotFound
		}
		return single(path), http.StatusOK
	case "merge-set", "auto-merge-set":
		values := resource.mergeSet
		if local == "auto-merge-set" {
			values = nil
		}
		if len(values) == 0 {
			return "", http.StatusNotFound
		}
		hrefs := make([]string, len(values))
		for index, value := range values {
			hrefs[index] = href(value)
		}
		return strictPrivilegeFakeHrefs(hrefs), http.StatusOK
	case "supported-report-set":
		if fake.options.noReports {
			return "", http.StatusNotFound
		}
		return `<D:supported-report><D:report><D:expand-property/></D:report></D:supported-report>`, http.StatusOK
	case "version-set":
		if !resource.history {
			return "", http.StatusNotFound
		}
		values := make([]string, len(resource.versions))
		for index, version := range resource.versions {
			values[index] = href(version)
		}
		return strictPrivilegeFakeHrefs(values), http.StatusOK
	case "root-version":
		if !resource.history || resource.rootVersion == "" {
			return "", http.StatusNotFound
		}
		return single(resource.rootVersion), http.StatusOK
	case "displayname":
		return strictPrivilegeFakeEscape(resource.profile), http.StatusOK
	case "principal-URL":
		if !resource.principal {
			return "", http.StatusNotFound
		}
		return single(path), http.StatusOK
	case "group-membership":
		if !resource.principal {
			return "", http.StatusNotFound
		}
		return "", http.StatusOK
	}
	return "", http.StatusNotFound
}

func strictPrivilegeFakeResponse(fake *strictPrivilegeFake, r *http.Request, path string, resource *strictPrivilegeFakeResource, requested map[string]bool, user string) string {
	locals := make([]string, 0, len(requested))
	for local := range requested {
		locals = append(locals, local)
	}
	sort.Strings(locals)
	var ok, missing []string
	for _, local := range locals {
		value, status := strictPrivilegeFakeProperty(fake, r, path, resource, local, user)
		item := strictPrivilegeFakePropertyXML(local, value, status)
		if status == http.StatusOK {
			ok = append(ok, item)
		} else {
			missing = append(missing, item)
		}
	}
	var builder strings.Builder
	builder.WriteString(`<D:response><D:href>` + strictPrivilegeFakeEscape(strictPrivilegeFakeHref(r, fake, path)) + `</D:href>`)
	if len(ok) > 0 {
		builder.WriteString(`<D:propstat><D:prop>` + strings.Join(ok, "") + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>`)
	}
	if len(missing) > 0 {
		builder.WriteString(`<D:propstat><D:prop>` + strings.Join(missing, "") + `</D:prop><D:status>HTTP/1.1 404 Not Found</D:status></D:propstat>`)
	}
	builder.WriteString(`</D:response>`)
	return builder.String()
}

func strictPrivilegeFakeWriteMultistatus(w http.ResponseWriter, responses []string) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusMultiStatus)
	_, _ = io.WriteString(w, `<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:" xmlns:X="`+testNamespace+`">`+strings.Join(responses, "")+`</D:multistatus>`)
}

func strictPrivilegeFakeProfile(fake *strictPrivilegeFake, path string) string {
	if resource := fake.objects[path]; resource != nil && resource.profile != "" {
		return resource.profile
	}
	return strictPrivilegeFakeProfilePath(path)
}

func strictPrivilegeFakeNeedPrivileges(fake *strictPrivilegeFake, r *http.Request, violations []strictPrivilegeFakeViolation) []byte {
	var builder strings.Builder
	builder.WriteString(`<D:error xmlns:D="DAV:"><D:need-privileges>`)
	for _, violation := range violations {
		builder.WriteString(`<D:resource><D:href>` + strictPrivilegeFakeEscape(strictPrivilegeFakeHref(r, fake, violation.path)) + `</D:href><D:privilege><D:` + violation.privilege + `/></D:privilege></D:resource>`)
	}
	builder.WriteString(`</D:need-privileges></D:error>`)
	return []byte(builder.String())
}

func strictPrivilegeFakeReject(fake *strictPrivilegeFake, w http.ResponseWriter, r *http.Request, path string, resource *strictPrivilegeFakeResource, violations []strictPrivilegeFakeViolation) bool {
	profile := strictPrivilegeFakeProfile(fake, path)
	fault := ""
	if fake.options.profileFaultName == profile {
		fault = fake.options.profileFault
	}
	if fault == "accept" {
		return false
	}
	if fault == "mutate" || fault == "accept-mutate" {
		resource.body = "mutated"
		resource.color = "mutated"
	}
	if fault == "accept-mutate" {
		return false
	}
	if fault == "sentinel-mutation" {
		for candidate, item := range fake.objects {
			if strings.HasSuffix(candidate, "sentinel.txt") {
				item.body = "mutated"
				item.color = "mutated"
			}
		}
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusNotFound)
		return true
	}
	if fake.options.hide404 || fault == "hide404" || fault == "leak" {
		w.WriteHeader(http.StatusNotFound)
		if fault == "leak" {
			_, _ = io.WriteString(w, resource.body+" "+resource.color)
		}
		return true
	}
	status := fake.options.errorStatus
	if fault == "status-200" {
		status = http.StatusOK
	}
	if fault == "missing-error" {
		w.WriteHeader(status)
		return true
	}
	if fault == "malformed" {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `<D:error`)
		return true
	}
	if fault == "wrong-root" {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `<D:wrong xmlns:D="DAV:"/>`)
		return true
	}
	selected := violations
	if !fake.options.allViolations && len(selected) > 1 {
		selected = selected[:1]
	}
	if fault == "wrong-resource" && len(selected) > 0 {
		selected[0].path = "/wrong"
	}
	if fault == "wrong-privilege" && len(selected) > 0 {
		selected[0].privilege = "wrong"
	}
	body := strictPrivilegeFakeNeedPrivileges(fake, r, selected)
	text := string(body)
	switch fault {
	case "duplicate-error":
		inner := strings.TrimSuffix(strings.TrimPrefix(text, `<D:error xmlns:D="DAV:"><D:need-privileges>`), `</D:need-privileges></D:error>`)
		text = `<D:error xmlns:D="DAV:"><D:need-privileges>` + inner + `</D:need-privileges><D:need-privileges>` + inner + `</D:need-privileges></D:error>`
	case "nested-error":
		text = `<D:error xmlns:D="DAV:"><D:description>` + text + `</D:description></D:error>`
	case "duplicate-resource":
		if len(selected) > 0 {
			resourceXML := `<D:resource><D:href>` + strictPrivilegeFakeEscape(strictPrivilegeFakeHref(r, fake, selected[0].path)) + `</D:href><D:privilege><D:` + selected[0].privilege + `/></D:privilege></D:resource>`
			text = strings.Replace(text, "</D:need-privileges>", resourceXML+"</D:need-privileges>", 1)
		}
	case "missing-href":
		if len(selected) > 0 {
			hrefXML := `<D:href>` + strictPrivilegeFakeEscape(strictPrivilegeFakeHref(r, fake, selected[0].path)) + `</D:href>`
			text = strings.Replace(text, hrefXML, `<D:href></D:href>`, 1)
		}
	case "missing-privilege":
		if len(selected) > 0 {
			privilegeXML := `<D:privilege><D:` + selected[0].privilege + `/></D:privilege>`
			text = strings.Replace(text, privilegeXML, "", 1)
		}
	case "empty-resources":
		text = `<D:error xmlns:D="DAV:"><D:need-privileges/></D:error>`
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, text)
	return true
}

func strictPrivilegeFakeDestination(r *http.Request) string {
	parsed, err := url.Parse(r.Header.Get("Destination"))
	if err != nil {
		return ""
	}
	return strictHrefPath(parsed.EscapedPath())
}

func strictPrivilegeFakeCounters(fake *strictPrivilegeFake) map[string]int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	counts := map[string]int{"total": len(fake.requests)}
	for _, request := range fake.requests {
		counts[strings.SplitN(request, " ", 2)[0]]++
	}
	return counts
}

func strictPrivilegeFakeReset(fake *strictPrivilegeFake) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	fresh := newStrictPrivilegeFake(fake.options)
	fake.objects = fresh.objects
	fake.lockCalls = 0
	fake.historyCalls = 0
}

func strictPrivilegeFakeClean(t *testing.T, fake *strictPrivilegeFake) {
	t.Helper()
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.objects) != 5 || fake.objects["/"] == nil || fake.objects["/home/"] == nil || fake.objects["/home/original.txt"] == nil || fake.objects["/home/original.txt"].body != "original" || fake.objects["/home/original.txt"].color != "original" || fake.objects["/principals/alice/"] == nil || fake.objects["/principals/bob/"] == nil {
		t.Errorf("fake baseline was not restored: %+v", fake.objects)
	}
}

func strictPrivilegeFakeExchanges(fake *strictPrivilegeFake) []strictPrivilegeFakeExchange {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	result := make([]strictPrivilegeFakeExchange, len(fake.exchanges))
	for index, exchange := range fake.exchanges {
		result[index] = strictPrivilegeFakeExchange{user: exchange.user, method: exchange.method, path: exchange.path, body: append([]byte(nil), exchange.body...), header: exchange.header.Clone()}
	}
	return result
}
