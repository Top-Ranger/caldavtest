package groups

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const (
	davNamespace       = "DAV:"
	caldavNamespace    = "urn:ietf:params:xml:ns:caldav"
	carddavNamespace   = "urn:ietf:params:xml:ns:carddav"
	calendarserverNS   = "http://calendarserver.org/ns/"
	appleICALNamespace = "http://apple.com/ns/ical/"
	xmlNamespace       = "http://www.w3.org/XML/1998/namespace"
	testNamespace      = "urn:caldavtest:test"
)

func strictNoteStatus(t *harness.T, label string, resp *client.Response) {
	t.Notef("%s returned HTTP %d", label, resp.Status)
}

func strictNon2xx(t *harness.T, label string, resp *client.Response) bool {
	strictNoteStatus(t, label, resp)
	if resp.Status >= 200 && resp.Status < 300 {
		t.Errorf("%s: status %d, want non-2xx", label, resp.Status)
		return false
	}
	return true
}

func strictExpectStatus(t *harness.T, label string, resp *client.Response, codes ...int) bool {
	strictNoteStatus(t, label, resp)
	for _, code := range codes {
		if resp.Status == code {
			return true
		}
	}
	t.Errorf("%s: status %d, want %v", label, resp.Status, codes)
	return false
}

func strictHasXMLElement(body []byte, space, local string) (bool, error) {
	root, err := strictParseXML(body)
	if err != nil {
		return false, err
	}
	return strictXMLDescendant(root, space, local) != nil, nil
}

func strictExpectXMLElement(t *harness.T, label string, body []byte, space, local string) bool {
	found, err := strictHasXMLElement(body, space, local)
	if err != nil {
		t.Errorf("%s: malformed XML: %v", label, err)
		return false
	}
	if !found {
		t.Errorf("%s: missing {%s}%s", label, space, local)
		return false
	}
	return true
}

func strictExpectPrecondition(t *harness.T, label string, body []byte, space, local string) *strictXMLNode {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed error XML: %v", label, err)
		return nil
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s: error response root is not DAV:error", label)
		return nil
	}
	for _, child := range root.Children {
		if child.Name.Space == space && child.Name.Local == local {
			return child
		}
	}
	t.Errorf("%s: DAV:error missing direct child {%s}%s", label, space, local)
	return nil
}

func strictExpectError(t *harness.T, label string, resp *client.Response, status int, space, local string) bool {
	ok := true
	if status == 0 {
		ok = strictNon2xx(t, label, resp)
	} else {
		ok = strictExpectStatus(t, label, resp, status)
	}
	return strictExpectPrecondition(t, label, resp.Body, space, local) != nil && ok
}

func strictNoteUnsupportedFilter(t *harness.T, body []byte, space string) {
	root, err := strictParseXML(body)
	if err != nil {
		return
	}
	precondition := strictXMLDescendant(root, space, "supported-filter")
	if precondition != nil && len(precondition.Children) == 0 {
		t.Notef("SHOULD: supported-filter omitted the unsupported filter element")
	}
}

func strictNoteConflictHref(t *harness.T, label string, body []byte, space, local string) {
	root, err := strictParseXML(body)
	if err != nil {
		return
	}
	precondition := strictXMLDescendant(root, space, local)
	if precondition != nil && strictXMLFirst(precondition, davNamespace, "href") == nil {
		t.Notef("SHOULD: %s omitted the conflicting DAV:href", label)
	}
}

func strictNoteXMLElement(t *harness.T, label string, body []byte, space, local string) {
	found, err := strictHasXMLElement(body, space, local)
	if err != nil {
		t.Notef("SHOULD: %s did not return well-formed XML containing {%s}%s: %v", label, space, local, err)
		return
	}
	if !found {
		t.Notef("SHOULD: %s omitted {%s}%s", label, space, local)
	}
}

func strictNotePrecondition(t *harness.T, label string, body []byte, space, local string) {
	root, err := strictParseXML(body)
	if err == nil && root != nil && root.Name.Space == davNamespace && root.Name.Local == "error" && strictXMLFirst(root, space, local) != nil {
		return
	}
	if err != nil {
		t.Notef("SHOULD: %s omitted a well-formed DAV:error containing {%s}%s: %v", label, space, local, err)
		return
	}
	t.Notef("SHOULD: %s omitted top-level DAV:error containing {%s}%s", label, space, local)
}

func strictExpectErrorIn(t *harness.T, label string, resp *client.Response, space, local string, codes ...int) bool {
	ok := strictExpectStatus(t, label, resp, codes...)
	return strictExpectPrecondition(t, label, resp.Body, space, local) != nil && ok
}

func strictErrorPrecondition(body []byte, space, local string) bool {
	root, err := strictParseXML(body)
	if err != nil || root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		return false
	}
	for _, child := range root.Children {
		if child.Name.Space == space && child.Name.Local == local {
			return true
		}
	}
	return false
}

func strictStatusCode(t *harness.T, label, status string) int {
	code, err := dav.StatusCode(status)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return 0
	}
	return code
}

func strictChildNames(innerXML string) ([]xml.Name, error) {
	dec := xml.NewDecoder(strings.NewReader(innerXML))
	var names []xml.Name
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return names, nil
		}
		if err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				names = append(names, v.Name)
			}
		case xml.EndElement:
			depth--
		}
	}
}

func strictPropstat(r *dav.Response, space, local string, codes ...int) *dav.Propstat {
	if r == nil {
		return nil
	}
	for i := range r.Propstats {
		ps := &r.Propstats[i]
		code, err := dav.StatusCode(ps.Status)
		if err != nil {
			continue
		}
		if len(codes) > 0 {
			matched := false
			for _, want := range codes {
				if code == want {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		names := ps.Prop.ChildNames
		if names == nil {
			var err error
			names, err = strictChildNames(ps.Prop.InnerXML)
			if err != nil {
				continue
			}
		}
		for _, name := range names {
			if name.Space == space && name.Local == local {
				return ps
			}
		}
	}
	return nil
}

func strictPropText(ps *dav.Propstat, space, local string) (string, bool) {
	if ps == nil {
		return "", false
	}
	for i, name := range ps.Prop.ChildNames {
		if name.Space == space && name.Local == local {
			if i < len(ps.Prop.ChildTexts) {
				return strings.TrimSpace(ps.Prop.ChildTexts[i]), true
			}
			return "", true
		}
	}
	return "", false
}

func strictPropEmpty(ps *dav.Propstat, space, local string) (bool, bool) {
	if ps == nil {
		return false, false
	}
	for i, name := range ps.Prop.ChildNames {
		if name.Space == space && name.Local == local {
			return i < len(ps.Prop.ChildEmpty) && ps.Prop.ChildEmpty[i], true
		}
	}
	return false, false
}

func strictExpectPropstat(t *harness.T, label string, r *dav.Response, space, local string, codes ...int) bool {
	if ps := strictPropstat(r, space, local, codes...); ps != nil {
		return true
	}
	t.Errorf("%s: missing propstat for {%s}%s with status %v", label, space, local, codes)
	return false
}

func strictProtectedPropupdateResponse(t *harness.T, label, path string, resp *client.Response) *dav.Response {
	if resp.Status == 207 {
		ms := t.ExpectMultistatus(resp)
		return strictResponse(t, ms, path, label)
	}
	strictNoteStatus(t, label+" high-level rejection", resp)
	if resp.Status < 400 || resp.Status >= 500 {
		t.Errorf("%s: status %d, want 207 property failure or high-level 4xx rejection", label, resp.Status)
	}
	return nil
}

func strictExpectFailedPropstat(t *harness.T, label string, r *dav.Response, space, local string, usualStatus int) *dav.Propstat {
	ps := strictPropstat(r, space, local)
	if ps == nil {
		t.Errorf("%s: missing propstat for {%s}%s", label, space, local)
		return nil
	}
	code, err := dav.StatusCode(ps.Status)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return ps
	}
	if code >= 200 && code < 300 {
		t.Errorf("%s: property unexpectedly succeeded with propstat %d", label, code)
	} else if usualStatus != 0 && code != usualStatus {
		t.Notef("%s: failing propstat used HTTP %d instead of the usual %d", label, code, usualStatus)
	}
	return ps
}

func strictExpectNo200Propstats(t *harness.T, label string, r *dav.Response) {
	if r == nil {
		t.Errorf("%s: missing multistatus response", label)
		return
	}
	for _, ps := range r.Propstats {
		if code, err := dav.StatusCode(ps.Status); err == nil && code == 200 {
			t.Errorf("%s: atomic failure contains a 200 propstat", label)
		}
	}
}

func strictResponse(t *harness.T, ms *dav.Multistatus, path, label string) *dav.Response {
	if ms == nil {
		t.Errorf("%s: missing multistatus", label)
		return nil
	}
	want := strictHrefPath("/" + strings.TrimPrefix(strings.TrimSpace(path), "/"))
	for i := range ms.Responses {
		r := &ms.Responses[i]
		got := strictHrefPath(r.Href)
		if got == want || want != "" && strings.HasSuffix(got, "/"+strings.TrimPrefix(want, "/")) {
			return r
		}
	}
	t.Errorf("%s: multistatus missing %s", label, path)
	return nil
}

func strictDeadPropertyRefusal(status int, highLevel bool) bool {
	switch status {
	case http.StatusForbidden, http.StatusConflict, http.StatusUnprocessableEntity, http.StatusFailedDependency, http.StatusNotImplemented:
		return true
	case http.StatusMethodNotAllowed, http.StatusUnsupportedMediaType:
		return highLevel
	}
	return false
}

func strictSetDeadProperty(ctx context.Context, t *harness.T, path, local, value string) bool {
	property := `<X:` + local + ` xmlns:X="` + testNamespace + `">` + value + `</X:` + local + `>`
	resp, err := t.Fixtures.Request(ctx, "PROPPATCH", path, dav.PropPatchSetBody(property), nil)
	if err != nil {
		t.Errorf("set dead property %s on %s: %v", local, path, err)
		return false
	}
	if strictDeadPropertyRefusal(resp.Status, true) {
		t.Skipf("optional dead property %s on %s refused with HTTP %d; arbitrary dead properties are a SHOULD in RFC 4918 section 9.2", local, path, resp.Status)
		return false
	}
	if resp.Status != http.StatusMultiStatus {
		t.Errorf("PROPPATCH %s on %s: status %d, want 207", local, path, resp.Status)
		return false
	}
	ms, err := dav.ParseMultistatus(resp.Body)
	if err != nil {
		t.Errorf("PROPPATCH %s on %s: malformed multistatus: %v", local, path, err)
		return false
	}
	response := strictResponse(t, ms, path, "PROPPATCH "+local)
	if response == nil {
		return false
	}
	var codes []int
	for i := range response.Propstats {
		propstat := &response.Propstats[i]
		names := propstat.Prop.ChildNames
		if names == nil {
			names, err = strictChildNames(propstat.Prop.InnerXML)
			if err != nil {
				t.Errorf("PROPPATCH %s on %s: malformed property list: %v", local, path, err)
				return false
			}
		}
		matched := false
		for _, name := range names {
			matched = matched || name.Space == testNamespace && name.Local == local
		}
		if !matched {
			continue
		}
		code, statusErr := dav.StatusCode(propstat.Status)
		if statusErr != nil {
			t.Errorf("PROPPATCH %s on %s: invalid propstat status: %v", local, path, statusErr)
			return false
		}
		codes = append(codes, code)
	}
	if len(codes) == 0 {
		return strictExpectPropstat(t, "PROPPATCH "+local, response, testNamespace, local, 200)
	}
	if len(codes) == 1 && codes[0] == http.StatusOK {
		return true
	}
	refused := true
	for _, code := range codes {
		refused = refused && strictDeadPropertyRefusal(code, false)
	}
	if refused {
		t.Skipf("optional dead property %s on %s refused with propstat HTTP %d; arbitrary dead properties are a SHOULD in RFC 4918 section 9.2", local, path, codes[0])
		return false
	}
	t.Errorf("PROPPATCH %s on %s: conflicting or unexpected propstat statuses %v, want one 200 or an explicit optional-property refusal", local, path, codes)
	return false
}

func strictGET(ctx context.Context, t *harness.T, path string) ([]byte, string, bool) {
	resp, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		t.Errorf("GET %s: %v", path, err)
		return nil, "", false
	}
	if resp.Status != 200 {
		t.Errorf("GET %s: status %d, want 200", path, resp.Status)
		return nil, "", false
	}
	return resp.Body, resp.Headers.Get("ETag"), true
}

func strictExpectGETBody(ctx context.Context, t *harness.T, path, want, label string) (string, bool) {
	body, etag, ok := strictGET(ctx, t, path)
	if !ok {
		return "", false
	}
	if string(body) != want {
		t.Errorf("%s: GET body %q, want %q", label, body, want)
		return etag, false
	}
	return etag, true
}

func strictExpectLocation(t *harness.T, label string, resp *client.Response) string {
	location := strings.TrimSpace(resp.Headers.Get("Location"))
	u, err := url.Parse(location)
	if location == "" || err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		t.Errorf("%s: Location = %q, want an absolute HTTP(S) URL", label, location)
		return ""
	}
	return location
}

func strictExpectNoCache(t *harness.T, label string, resp *client.Response) {
	if !strictHeaderToken(resp.Headers, "Cache-Control", "no-cache") &&
		!strictHeaderToken(resp.Headers, "Cache-Control", "no-store") {
		t.Errorf("%s: Cache-Control = %q, want no-cache or no-store", label, resp.Headers.Get("Cache-Control"))
	}
}

func strictValidCollationIdentifier(identifier string) bool {
	return identifier != "" && !strings.Contains(identifier, "*")
}

// strictValidCalAddressURI reports whether value is a RFC 5545 §3.3.3
// CAL-ADDRESS: an absolute URI per RFC 3986. A mailto URI must contain an
// address (('@' in the opaque part or path)). Relative references such as
// "/dav/principals/user/" are not valid CAL-ADDRESS values.
func strictValidCalAddressURI(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, " \t\r\n") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || !u.IsAbs() || u.Scheme == "" {
		return false
	}
	if u.Scheme == "mailto" {
		return strings.Contains(u.Opaque, "@") || strings.Contains(u.Path, "@")
	}
	return true
}

func strictWeakETag(etag string) string {
	if strings.HasPrefix(etag, "W/") {
		return etag
	}
	return "W/" + etag
}

func strictHeaderToken(hdr map[string][]string, name, want string) bool {
	for _, value := range hdr[http.CanonicalHeaderKey(name)] {
		for _, token := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), want) {
				return true
			}
		}
	}
	return false
}

type strictXMLNode struct {
	Name     xml.Name
	Attr     []xml.Attr
	Text     string
	Children []*strictXMLNode
}

func strictParseXML(body []byte) (*strictXMLNode, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	var root *strictXMLNode
	var stack []*strictXMLNode
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			if len(stack) != 0 {
				return nil, io.ErrUnexpectedEOF
			}
			if root == nil {
				return nil, fmt.Errorf("empty XML document")
			}
			return root, nil
		}
		if err != nil {
			return nil, err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			node := &strictXMLNode{Name: v.Name, Attr: v.Attr}
			if len(stack) == 0 {
				if root != nil {
					return nil, fmt.Errorf("multiple XML root elements")
				}
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].Text += string(v)
			} else if strings.TrimSpace(string(v)) != "" {
				return nil, fmt.Errorf("character data outside the XML root")
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, fmt.Errorf("unexpected XML end element")
			}
			stack = stack[:len(stack)-1]
		}
	}
}

func strictXMLChildren(node *strictXMLNode, space, local string) []*strictXMLNode {
	if node == nil {
		return nil
	}
	var out []*strictXMLNode
	for _, child := range node.Children {
		if child.Name.Space == space && child.Name.Local == local {
			out = append(out, child)
		}
	}
	return out
}

func strictXMLFirst(node *strictXMLNode, space, local string) *strictXMLNode {
	children := strictXMLChildren(node, space, local)
	if len(children) == 0 {
		return nil
	}
	return children[0]
}

func strictXMLText(node *strictXMLNode) string {
	if node == nil {
		return ""
	}
	text := node.Text
	for _, child := range node.Children {
		text += strictXMLText(child)
	}
	return strings.TrimSpace(text)
}

func strictXMLDescendant(node *strictXMLNode, space, local string) *strictXMLNode {
	if node == nil {
		return nil
	}
	if node.Name.Space == space && node.Name.Local == local {
		return node
	}
	for _, child := range node.Children {
		if found := strictXMLDescendant(child, space, local); found != nil {
			return found
		}
	}
	return nil
}

func strictXMLResponse(root *strictXMLNode, path string) *strictXMLNode {
	want := strictHrefPath(path)
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		got := strictHrefPath(href)
		if got == want || want != "" && strings.HasSuffix(got, "/"+strings.TrimPrefix(want, "/")) {
			return response
		}
	}
	return nil
}

func strictXMLProperty(response *strictXMLNode, space, local string, code int) *strictXMLNode {
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
		got, err := dav.StatusCode(status)
		if err != nil || got != code {
			continue
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		for _, child := range strictXMLChildren(prop, space, local) {
			return child
		}
	}
	return nil
}

func strictPrincipalMatchResponse(t *harness.T, label, path string, body []byte) *strictXMLNode {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed principal-match response: %v", label, err)
		return nil
	}
	if root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: response root = {%s}%s, want DAV:multistatus", label, root.Name.Space, root.Name.Local)
		return nil
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		t.Errorf("%s: principal-match returned %d responses, want exactly 1", label, len(responses))
		return nil
	}
	response := responses[0]
	href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
	if href == "" || !strictSameHref(href, path) {
		t.Errorf("%s: response href = %q, want %q", label, href, path)
		return nil
	}
	if strictXMLProperty(response, davNamespace, "resourcetype", 200) == nil {
		t.Errorf("%s: missing 200 propstat for requested DAV:resourcetype", label)
		return nil
	}
	return response
}

func strictExpectACLOrder(t *harness.T, label string, body []byte, want ...string) {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed ACL response: %v", label, err)
		return
	}
	acl := strictXMLDescendant(root, davNamespace, "acl")
	if acl == nil {
		t.Errorf("%s: response omitted DAV:acl", label)
		return
	}
	var got []string
	for _, ace := range strictXMLChildren(acl, davNamespace, "ace") {
		switch {
		case strictXMLFirst(ace, davNamespace, "grant") != nil:
			got = append(got, "grant")
		case strictXMLFirst(ace, davNamespace, "deny") != nil:
			got = append(got, "deny")
		}
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("%s: ACE order = %v, want %v", label, got, want)
	}
}

func strictXMLAttr(node *strictXMLNode, space, local string) string {
	if node == nil {
		return ""
	}
	for _, attr := range node.Attr {
		if attr.Name.Space == space && attr.Name.Local == local {
			return attr.Value
		}
	}
	return ""
}

func strictCanonicalHref(href string) string {
	if unescaped, err := url.PathUnescape(href); err == nil {
		href = unescaped
	}
	prefix := ""
	if i := strings.Index(href, "://"); i >= 0 {
		prefix = href[:i+3]
		href = href[i+3:]
	}
	for strings.Contains(href, "//") {
		href = strings.ReplaceAll(href, "//", "/")
	}
	if href != "/" {
		href = strings.TrimSuffix(href, "/")
	}
	return prefix + href
}

func strictHTTPURL(value string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || !u.IsAbs() || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	return strictCanonicalHref(u.String()), true
}

func strictHrefPath(value string) string {
	value = strings.TrimSpace(value)
	if u, err := url.Parse(value); err == nil && u.IsAbs() && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
		value = u.EscapedPath()
	}
	return strictCanonicalHref(value)
}

func strictSameHref(a, b string) bool {
	aURL, aErr := url.Parse(strings.TrimSpace(a))
	bURL, bErr := url.Parse(strings.TrimSpace(b))
	aAbsolute := aErr == nil && aURL.IsAbs() && aURL.Host != "" && (aURL.Scheme == "http" || aURL.Scheme == "https")
	bAbsolute := bErr == nil && bURL.IsAbs() && bURL.Host != "" && (bURL.Scheme == "http" || bURL.Scheme == "https")
	if aAbsolute && bAbsolute {
		aCanonical, aOK := strictHTTPURL(a)
		bCanonical, bOK := strictHTTPURL(b)
		return aOK && bOK && aCanonical == bCanonical
	}
	return strictHrefPath(a) == strictHrefPath(b)
}

func strictXMLHrefs(node *strictXMLNode) []string {
	var hrefs []string
	for _, href := range strictXMLChildren(node, davNamespace, "href") {
		hrefs = append(hrefs, strictXMLText(href))
	}
	return hrefs
}

func strictHrefSetContains(hrefs []string, want string) bool {
	for _, href := range hrefs {
		if strictSameHref(href, want) {
			return true
		}
	}
	return false
}

func strictHrefSetEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	used := make([]bool, len(b))
	for _, av := range a {
		matched := false
		for i, bv := range b {
			if !used[i] && strictSameHref(av, bv) {
				used[i] = true
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func strictPrincipalHref(value string, base *url.URL) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return "", false
	}
	if !u.IsAbs() {
		if base == nil {
			return "", false
		}
		u = base.ResolveReference(u)
	}
	if u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	return strictCanonicalHref(u.String()), true
}

func strictCurrentPrincipal(t *harness.T, label string, resp *client.Response, resource string, requireMatch bool) string {
	ms := t.ExpectMultistatus(resp)
	var href string
	if ms != nil && len(ms.Responses) == 1 && t.Client != nil && resp.URL != nil {
		target, resolved, err := strictSingleTargetResponse(t.Client, resp, label)
		if err != nil {
			t.Errorf("%s: %v", label, err)
			return ""
		}
		property := strictXMLProperty(target, davNamespace, "current-user-principal", 200)
		hrefs := strictXMLChildren(property, davNamespace, "href")
		if property == nil || len(hrefs) != 1 {
			t.Errorf("%s: missing successful DAV:current-user-principal propstat", label)
			return ""
		}
		href = strings.TrimSpace(strictXMLText(hrefs[0]))
		if strictPrincipalMatchPath(resolved) != strictPrincipalMatchPath(resource) {
			t.Notef("%s accepted canonical response href %s for %s", label, resolved, resource)
		}
	} else {
		r := strictResponse(t, ms, resource, label)
		ps := strictPropstat(r, davNamespace, "current-user-principal", 200)
		if ps == nil {
			t.Errorf("%s: missing successful DAV:current-user-principal propstat", label)
			return ""
		}
		href = strings.TrimSpace(ps.Prop.CurrentUserPrincipal.Href)
	}
	canonical, ok := strictPrincipalHref(href, resp.URL)
	if !ok {
		t.Errorf("%s: current-user-principal = %q, want an absolute or resolvable HTTP(S) href", label, href)
		return ""
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed principal response: %v", label, err)
		return ""
	}
	matches := false
	for _, property := range []string{"principal-URL", "alternate-URI-set"} {
		node := strictXMLDescendant(root, davNamespace, property)
		for _, hrefNode := range strictXMLChildren(node, davNamespace, "href") {
			candidate, valid := strictPrincipalHref(strictXMLText(hrefNode), resp.URL)
			if valid && candidate == canonical {
				matches = true
			}
		}
		if property == "principal-URL" && node != nil {
			if candidate, valid := strictPrincipalHref(strictXMLText(node), resp.URL); valid && candidate == canonical {
				matches = true
			}
		}
	}
	if requireMatch && !matches {
		t.Errorf("%s: current-user-principal %q does not match principal-URL or alternate-URI-set", label, href)
	}
	return canonical
}

func strictSyncResponseShapes(t *harness.T, label string, body []byte, allowTruncation bool) map[string]bool {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return nil
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: response root is not DAV:multistatus", label)
		return nil
	}
	seen := map[string]bool{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		canonical := strictHrefPath(href)
		if canonical == "" || seen[canonical] {
			t.Errorf("%s: duplicate or empty response href %q", label, href)
			continue
		}
		seen[canonical] = true
		statuses := strictXMLChildren(response, davNamespace, "status")
		propstats := strictXMLChildren(response, davNamespace, "propstat")
		if len(statuses) == 1 && len(propstats) == 0 {
			code, statusErr := dav.StatusCode(strictXMLText(statuses[0]))
			if statusErr == nil && code == 507 && allowTruncation {
				continue
			}
			if statusErr == nil && code == 404 {
				continue
			}
			if statusErr == nil && code == 403 {
				errors := strictXMLChildren(response, davNamespace, "error")
				if len(errors) == 1 {
					supportedReport := strictXMLFirst(errors[0], davNamespace, "supported-report") != nil
					traversalSupported := strictXMLFirst(errors[0], davNamespace, "sync-traversal-supported") != nil
					if supportedReport != traversalSupported {
						continue
					}
				}
			}
		}
		if len(statuses) != 0 {
			t.Errorf("%s: response %s has an invalid response-level status shape", label, href)
			continue
		}
		if len(propstats) == 0 {
			t.Errorf("%s: changed response %s has no propstat", label, href)
		}
	}
	return seen
}

func strictITIPStatusClass(status string) (byte, bool) {
	statusParts := strings.SplitN(status, ";", 2)
	if len(statusParts) != 2 {
		return 0, false
	}
	parts := strings.Split(statusParts[0], ".")
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || parts[0][0] < '1' || parts[0][0] > '5' {
		return 0, false
	}
	for _, part := range parts {
		if part == "" {
			return 0, false
		}
		for i := range part {
			if part[i] < '0' || part[i] > '9' {
				return 0, false
			}
		}
	}
	return parts[0][0], true
}

func strictExpectScheduleResponse(t *harness.T, label string, resp *client.Response, recipients map[string]bool) {
	strictExpectStatus(t, label, resp, 200)
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed schedule-response: %v", label, err)
		return
	}
	if root == nil || root.Name.Space != caldavNamespace || root.Name.Local != "schedule-response" {
		t.Errorf("%s: response root is not CALDAV:schedule-response", label)
		return
	}
	responses := strictXMLChildren(root, caldavNamespace, "response")
	if len(responses) != len(recipients) {
		t.Errorf("%s: got %d recipient responses, want %d", label, len(responses), len(recipients))
	}
	seen := map[string]bool{}
	for _, response := range responses {
		recipientNodes := strictXMLChildren(response, caldavNamespace, "recipient")
		statusNodes := strictXMLChildren(response, caldavNamespace, "request-status")
		if len(recipientNodes) != 1 || len(statusNodes) != 1 {
			t.Errorf("%s: each recipient response needs exactly one recipient and request-status", label)
			continue
		}
		hrefNodes := strictXMLChildren(recipientNodes[0], davNamespace, "href")
		if len(hrefNodes) != 1 {
			t.Errorf("%s: recipient must contain exactly one DAV:href", label)
			continue
		}
		href := strictXMLText(hrefNodes[0])
		wantSuccess, expected := recipients[href]
		if !expected || seen[href] {
			t.Errorf("%s: unexpected or duplicate recipient %q", label, href)
			continue
		}
		seen[href] = true
		status := strictXMLText(statusNodes[0])
		class, validStatus := strictITIPStatusClass(status)
		if !validStatus {
			t.Errorf("%s: recipient %s has invalid request-status %q", label, href, status)
		} else if wantSuccess && class != '2' || !wantSuccess && class == '2' {
			t.Errorf("%s: recipient %s request-status = %q, want success=%v", label, href, status, wantSuccess)
		}
		data := strictXMLChildren(response, caldavNamespace, "calendar-data")
		if len(data) > 1 {
			t.Errorf("%s: recipient %s has multiple calendar-data elements", label, href)
		}
		if wantSuccess && (len(data) != 1 || !strings.Contains(strictXMLText(data[0]), "BEGIN:VFREEBUSY")) {
			t.Errorf("%s: successful recipient %s omitted VFREEBUSY calendar-data", label, href)
		}
	}
	for href := range recipients {
		if !seen[href] {
			t.Errorf("%s: missing response for recipient %s", label, href)
		}
	}
}

func strictExpectExpandedProperty(t *harness.T, label string, body []byte, outer, inner string) {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("%s: response root is not DAV:multistatus", label)
		return
	}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
			status := strictXMLText(strictXMLFirst(propstat, davNamespace, "status"))
			code, statusErr := dav.StatusCode(status)
			if statusErr != nil || code != 200 {
				continue
			}
			prop := strictXMLFirst(propstat, davNamespace, "prop")
			outerNode := strictXMLFirst(prop, davNamespace, outer)
			for _, expanded := range strictXMLChildren(outerNode, davNamespace, "response") {
				for _, nestedStat := range strictXMLChildren(expanded, davNamespace, "propstat") {
					nestedStatus := strictXMLText(strictXMLFirst(nestedStat, davNamespace, "status"))
					nestedCode, nestedErr := dav.StatusCode(nestedStatus)
					nestedProp := strictXMLFirst(nestedStat, davNamespace, "prop")
					if nestedErr == nil && nestedCode == 200 && strictXMLFirst(nestedProp, davNamespace, inner) != nil {
						return
					}
				}
			}
		}
	}
	t.Errorf("%s: no successful nested expansion of DAV:%s to DAV:%s", label, outer, inner)
}

func strictExpectNeedPrivileges(t *harness.T, label string, resp *client.Response) bool {
	strictNoteStatus(t, label, resp)
	if resp.Status == 404 {
		t.Notef("%s: server hid the protected resource with 404", label)
		return true
	}
	if resp.Status != 403 {
		t.Errorf("%s: status %d, want 403 with DAV:need-privileges or existence-hiding 404", label, resp.Status)
		return false
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed error XML: %v", label, err)
		return false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		t.Errorf("%s: 403 body root is not DAV:error", label)
		return false
	}
	need := strictXMLFirst(root, davNamespace, "need-privileges")
	if need == nil {
		t.Errorf("%s: 403 DAV:error omitted DAV:need-privileges", label)
		return false
	}
	resources := strictXMLChildren(need, davNamespace, "resource")
	if len(resources) == 0 {
		t.Errorf("%s: DAV:need-privileges contains no resource", label)
		return false
	}
	valid := false
	for _, resource := range resources {
		href := strictXMLText(strictXMLFirst(resource, davNamespace, "href"))
		privilege := strictXMLFirst(resource, davNamespace, "privilege")
		if href != "" && privilege != nil && len(privilege.Children) > 0 {
			valid = true
		}
	}
	if !valid {
		t.Errorf("%s: need-privileges lacks a resource href and lacking privilege", label)
	}
	return valid
}

func strictExpectPrincipalSearchPropertySet(t *harness.T, label string, resp *client.Response) {
	strictNoteStatus(t, label, resp)
	if resp.Status != http.StatusOK {
		t.Errorf("%s: status %d, want 200", label, resp.Status)
		return
	}
	root, err := strictParseXML(resp.Body)
	if err != nil {
		t.Errorf("%s: malformed XML: %v", label, err)
		return
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "principal-search-property-set" {
		t.Errorf("%s: response root is not DAV:principal-search-property-set", label)
		return
	}
	entries := strictXMLChildren(root, davNamespace, "principal-search-property")
	english := false
	for i, entry := range entries {
		props := strictXMLChildren(entry, davNamespace, "prop")
		descriptions := strictXMLChildren(entry, davNamespace, "description")
		if len(props) != 1 || len(props[0].Children) != 1 || len(descriptions) != 1 {
			t.Errorf("%s: entry %d must contain one prop with one property and one description", label, i)
			continue
		}
		lang := strictXMLAttr(descriptions[0], xmlNamespace, "lang")
		if lang == "" {
			t.Errorf("%s: entry %d description omitted xml:lang", label, i)
		}
		if strings.EqualFold(lang, "en") || strings.HasPrefix(strings.ToLower(lang), "en-") {
			english = true
		}
	}
	if len(entries) > 0 && !english {
		t.Notef("SHOULD: Accept-Language: en was not reflected in the property descriptions")
	}
}

func strictWellKnown(ctx context.Context, t *harness.T, method string) error {
	type service struct {
		name    string
		enabled bool
	}
	services := []service{{"caldav", t.Feats.HasCalendar}, {"carddav", t.Feats.HasAddressbook}}
	supported := false
	for _, svc := range services {
		if !svc.enabled {
			continue
		}
		supported = true
		wellKnown := strings.TrimSuffix(t.Client.Root(), "/") + "/.well-known/" + svc.name
		body := []byte(nil)
		headers := map[string]string(nil)
		if method == "PROPFIND" {
			body = propfindProps("<D:current-user-principal/>")
			headers = map[string]string{"Depth": "0"}
		}
		resp, err := t.Client.Do(ctx, client.Request{Method: method, Path: wellKnown, Body: body, Headers: headers, NoRedirect: true, NoAuth: true})
		if err != nil {
			return err
		}
		if resp.Status == 401 {
			t.Notef("%s: unauthenticated well-known request returned 401; retrying authenticated", svc.name)
			resp, err = t.Client.Do(ctx, client.Request{Method: method, Path: wellKnown, Body: body, Headers: headers, NoRedirect: true})
			if err != nil {
				return err
			}
		}
		label := method + " /.well-known/" + svc.name
		if !strictExpectStatus(t, label, resp, 301, 302, 303, 307, 308) {
			continue
		}
		location := strings.TrimSpace(resp.Headers.Get("Location"))
		base, parseErr := url.Parse(wellKnown)
		reference, refErr := url.Parse(location)
		if location == "" || parseErr != nil || refErr != nil {
			t.Errorf("%s: invalid or missing Location", label)
			continue
		}
		target := base.ResolveReference(reference)
		if target.Host == "" || (target.Scheme != "http" && target.Scheme != "https") {
			t.Errorf("%s: Location does not resolve to an HTTP(S) service endpoint", label)
			continue
		}
		if resp.Headers.Get("Cache-Control") == "" {
			t.Notef("SHOULD: %s redirect omitted Cache-Control", label)
		}
		if target.Scheme != base.Scheme || target.Host != base.Host {
			t.Notef("%s: cross-origin Location recorded; credentials will not be forwarded", label)
			continue
		}
		if strictHrefPath(target.String()) == strictHrefPath(wellKnown) {
			t.Errorf("%s: Location leaves the service at the well-known URI", label)
			continue
		}
		followResp, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: target.String(), Body: propfindProps("<D:current-user-principal/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
		if err != nil {
			return err
		}
		strictCurrentPrincipal(t, label+" redirect target", followResp, target.EscapedPath(), false)
	}
	if !supported {
		return fmt.Errorf("no CalDAV or CardDAV service advertised: %w", fixtures.ErrUnsupported)
	}
	return nil
}

type strictActiveLock struct {
	LockType struct {
		Write *struct{} `xml:"write"`
	} `xml:"locktype"`
	LockScope struct {
		Exclusive *struct{} `xml:"exclusive"`
		Shared    *struct{} `xml:"shared"`
	} `xml:"lockscope"`
	Depth string `xml:"depth"`
	Owner struct {
		Href string `xml:"href"`
	} `xml:"owner"`
	Timeout   string `xml:"timeout"`
	LockToken struct {
		Href string `xml:"href"`
	} `xml:"locktoken"`
	LockRoot struct {
		Href string `xml:"href"`
	} `xml:"lockroot"`
}

func strictCheckLock(t *harness.T, label string, resp *client.Response, scope, owner, token, depth string, creation bool) (string, bool) {
	ok := strictExpectStatus(t, label, resp, 200)
	headerToken := strings.Trim(strings.TrimSpace(resp.Headers.Get("Lock-Token")), "<>")
	if creation {
		if headerToken == "" {
			t.Errorf("%s: LOCK creation omitted Lock-Token", label)
			ok = false
		}
		token = headerToken
	} else if headerToken != "" {
		t.Errorf("%s: LOCK refresh returned Lock-Token", label)
		ok = false
	}
	if token == "" {
		t.Errorf("%s: empty lock token", label)
		return "", false
	}
	var doc struct {
		XMLName     xml.Name
		ActiveLocks []strictActiveLock `xml:"lockdiscovery>activelock"`
	}
	if err := xml.Unmarshal(resp.Body, &doc); err != nil {
		t.Errorf("%s: malformed lockdiscovery: %v", label, err)
		return token, false
	}
	if doc.XMLName.Space != davNamespace || doc.XMLName.Local != "prop" {
		t.Errorf("%s: lock response root = {%s}%s, want DAV:prop", label, doc.XMLName.Space, doc.XMLName.Local)
		ok = false
	}
	found := false
	for _, lock := range doc.ActiveLocks {
		if lock.LockToken.Href != token {
			continue
		}
		found = true
		if lock.LockType.Write == nil {
			t.Errorf("%s: activelock is not a write lock", label)
			ok = false
		}
		if scope == "exclusive" && lock.LockScope.Exclusive == nil || scope == "shared" && lock.LockScope.Shared == nil {
			t.Errorf("%s: activelock has the wrong scope, want %s", label, scope)
			ok = false
		}
		if lock.Owner.Href != owner {
			t.Errorf("%s: owner = %q, want %q", label, lock.Owner.Href, owner)
			ok = false
		}
		if lock.Depth != depth {
			t.Errorf("%s: depth = %q, want %q", label, lock.Depth, depth)
			ok = false
		}
		if lock.LockRoot.Href == "" {
			t.Notef("SHOULD: %s omitted DAV:lockroot", label)
		}
	}
	if !found {
		t.Errorf("%s: lockdiscovery has no activelock for token %q", label, token)
		ok = false
	}
	return token, ok
}

func strictLockDiscovery(t *harness.T, label, path string, body []byte) *strictXMLNode {
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("%s: malformed multistatus: %v", label, err)
		return nil
	}
	response := strictXMLResponse(root, path)
	if response == nil {
		t.Errorf("%s: multistatus missing %s", label, path)
		return nil
	}
	discovery := strictXMLProperty(response, davNamespace, "lockdiscovery", 200)
	if discovery == nil {
		t.Errorf("%s: missing 200 propstat for DAV:lockdiscovery", label)
	}
	return discovery
}

func strictLockTokens(t *harness.T, label, path string, body []byte) ([]string, bool) {
	discovery := strictLockDiscovery(t, label, path, body)
	if discovery == nil {
		return nil, false
	}
	var tokens []string
	ok := true
	for _, active := range strictXMLChildren(discovery, davNamespace, "activelock") {
		locktoken := strictXMLFirst(active, davNamespace, "locktoken")
		token := strictXMLText(strictXMLFirst(locktoken, davNamespace, "href"))
		if token == "" {
			t.Errorf("%s: activelock omitted DAV:locktoken/DAV:href", label)
			ok = false
			continue
		}
		tokens = append(tokens, token)
	}
	return tokens, ok
}

func strictExpectActivelock(t *harness.T, label, path string, body []byte, token, scope, owner, depth, lockroot string) bool {
	discovery := strictLockDiscovery(t, label, path, body)
	if discovery == nil {
		return false
	}
	active := strictXMLChildren(discovery, davNamespace, "activelock")
	if len(active) != 1 {
		t.Errorf("%s: got %d activelock elements, want exactly 1", label, len(active))
		return false
	}
	lock := active[0]
	ok := true
	gotToken := strictXMLText(strictXMLFirst(strictXMLFirst(lock, davNamespace, "locktoken"), davNamespace, "href"))
	if gotToken != token {
		t.Errorf("%s: lock token = %q, want %q", label, gotToken, token)
		ok = false
	}
	if strictXMLFirst(strictXMLFirst(lock, davNamespace, "locktype"), davNamespace, "write") == nil {
		t.Errorf("%s: activelock is not a write lock", label)
		ok = false
	}
	lockscope := strictXMLFirst(lock, davNamespace, "lockscope")
	if strictXMLFirst(lockscope, davNamespace, scope) == nil {
		t.Errorf("%s: activelock scope is not %s", label, scope)
		ok = false
	}
	otherScope := "shared"
	if scope == "shared" {
		otherScope = "exclusive"
	}
	if strictXMLFirst(lockscope, davNamespace, otherScope) != nil {
		t.Errorf("%s: activelock also has %s scope", label, otherScope)
		ok = false
	}
	if got := strictXMLText(strictXMLFirst(lock, davNamespace, "depth")); got != depth {
		t.Errorf("%s: lock depth = %q, want %q", label, got, depth)
		ok = false
	}
	if ownerNode := strictXMLFirst(lock, davNamespace, "owner"); ownerNode != nil {
		gotOwner := strictXMLText(strictXMLFirst(ownerNode, davNamespace, "href"))
		if gotOwner != owner {
			t.Errorf("%s: lock owner = %q, want %q", label, gotOwner, owner)
			ok = false
		}
	}
	rootNode := strictXMLFirst(lock, davNamespace, "lockroot")
	if rootNode == nil {
		t.Notef("SHOULD: %s omitted DAV:lockroot", label)
	} else if gotRoot := strictXMLText(strictXMLFirst(rootNode, davNamespace, "href")); !strictSameHref(gotRoot, lockroot) {
		t.Errorf("%s: lock root = %q, want %q", label, gotRoot, lockroot)
		ok = false
	}
	return ok
}

func strictLockTimeout(t *harness.T, label string, resp *client.Response, token string) string {
	var doc struct {
		ActiveLocks []strictActiveLock `xml:"lockdiscovery>activelock"`
	}
	if err := xml.Unmarshal(resp.Body, &doc); err != nil {
		t.Errorf("%s: malformed lockdiscovery: %v", label, err)
		return ""
	}
	for _, lock := range doc.ActiveLocks {
		if lock.LockToken.Href != token {
			continue
		}
		timeout := strings.TrimSpace(lock.Timeout)
		if timeout == "Infinite" {
			t.Notef("%s: server selected Infinite timeout", label)
			return timeout
		}
		if seconds, ok := strings.CutPrefix(timeout, "Second-"); ok {
			value, err := strconv.ParseUint(seconds, 10, 32)
			if err == nil && value > 0 {
				t.Notef("%s: server selected timeout %s", label, timeout)
				return timeout
			}
		}
		t.Errorf("%s: invalid activelock timeout %q", label, timeout)
		return ""
	}
	t.Errorf("%s: lockdiscovery has no activelock for token %q", label, token)
	return ""
}
