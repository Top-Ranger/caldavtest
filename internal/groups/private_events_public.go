package groups

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPrivateEventsPublicUnavailable struct {
	label  string
	status int
}

func (e *strictPrivateEventsPublicUnavailable) Error() string {
	return fmt.Sprintf("%s unavailable with HTTP %d", e.label, e.status)
}

type strictPrivateEventsPublicPrivileges struct {
	canonical []string
	names     map[string]bool
}

func strictPrivateEventsPublicRequired(f *discovery.Features) bool {
	return strictPrivateEventsRequired(f) && f.HasACL && f.HasSecondUser && f.CurrentPrincipal != ""
}

func strictPrivateEventsPublicSetupError(err error) error {
	var unavailable *strictPrivateEventsPublicUnavailable
	if errors.As(err, &unavailable) {
		return fmt.Errorf("%v: %w", err, fixtures.ErrUnsupported)
	}
	return err
}

func strictPrivateEventsPublicCanonical(node *strictXMLNode) string {
	var builder strings.Builder
	fmt.Fprintf(&builder, "<%q %q", node.Name.Space, node.Name.Local)
	attributes := append([]xml.Attr(nil), node.Attr...)
	sort.Slice(attributes, func(i, j int) bool {
		if attributes[i].Name.Space != attributes[j].Name.Space {
			return attributes[i].Name.Space < attributes[j].Name.Space
		}
		if attributes[i].Name.Local != attributes[j].Name.Local {
			return attributes[i].Name.Local < attributes[j].Name.Local
		}
		return attributes[i].Value < attributes[j].Value
	})
	for _, attribute := range attributes {
		if attribute.Name.Space == "xmlns" || attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
			continue
		}
		fmt.Fprintf(&builder, " %q %q=%q", attribute.Name.Space, attribute.Name.Local, attribute.Value)
	}
	builder.WriteString(">")
	if strings.TrimSpace(node.Text) != "" {
		fmt.Fprintf(&builder, "%q", strings.TrimSpace(node.Text))
	}
	children := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		children = append(children, strictPrivateEventsPublicCanonical(child))
	}
	sort.Strings(children)
	for _, child := range children {
		builder.WriteString(child)
	}
	builder.WriteString(">")
	return builder.String()
}

func strictPrivateEventsPublicEncodeXML(encoder *xml.Encoder, node *strictXMLNode) error {
	attributes := make([]xml.Attr, 0, len(node.Attr))
	for _, attribute := range node.Attr {
		if attribute.Name.Space == "xmlns" || attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
			continue
		}
		attributes = append(attributes, attribute)
	}
	start := xml.StartElement{Name: node.Name, Attr: attributes}
	if err := encoder.EncodeToken(start); err != nil {
		return err
	}
	if node.Text != "" {
		if err := encoder.EncodeToken(xml.CharData([]byte(node.Text))); err != nil {
			return err
		}
	}
	for _, child := range node.Children {
		if err := strictPrivateEventsPublicEncodeXML(encoder, child); err != nil {
			return err
		}
	}
	return encoder.EncodeToken(start.End())
}

func strictPrivateEventsPublicRenderXML(node *strictXMLNode) (string, error) {
	var builder strings.Builder
	encoder := xml.NewEncoder(&builder)
	if err := strictPrivateEventsPublicEncodeXML(encoder, node); err != nil {
		return "", err
	}
	if err := encoder.Flush(); err != nil {
		return "", err
	}
	return builder.String(), nil
}

func strictPrivateEventsPublicACECanonicals(acl *strictXMLNode) ([]string, error) {
	if acl == nil || acl.Name.Space != davNamespace || acl.Name.Local != "acl" {
		return nil, fmt.Errorf("DAV:acl property has the wrong shape")
	}
	values := make([]string, 0, len(acl.Children))
	seenGrant := false
	for _, child := range acl.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "ace" {
			return nil, fmt.Errorf("DAV:acl contains unexpected {%s}%s", child.Name.Space, child.Name.Local)
		}
		grant := strictXMLFirst(child, davNamespace, "grant")
		deny := strictXMLFirst(child, davNamespace, "deny")
		if grant != nil && deny != nil || grant == nil && deny == nil {
			return nil, fmt.Errorf("DAV:ace must contain exactly one grant or deny")
		}
		if strictXMLFirst(child, davNamespace, "inherited") == nil {
			if deny != nil && seenGrant {
				return nil, fmt.Errorf("DAV:deny follows a non-inherited DAV:grant")
			}
			if grant != nil {
				seenGrant = true
			}
		}
		values = append(values, strictPrivateEventsPublicCanonical(child))
	}
	sort.Strings(values)
	return values, nil
}

func strictPrivateEventsPublicGrant(principal string) string {
	return `<D:ace><D:principal><D:href>` + xmlEsc(principal) + `</D:href></D:principal><D:grant><D:privilege><D:read/></D:privilege><D:privilege><D:write/></D:privilege></D:grant></D:ace>`
}

func strictPrivateEventsPublicACLRequest(acl *strictXMLNode, principal string) ([]byte, []string, error) {
	expected, err := strictPrivateEventsPublicACECanonicals(acl)
	if err != nil {
		return nil, nil, err
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:acl xmlns:D="DAV:">`)
	for _, ace := range acl.Children {
		if strictXMLFirst(ace, davNamespace, "protected") != nil || strictXMLFirst(ace, davNamespace, "inherited") != nil {
			continue
		}
		rendered, renderErr := strictPrivateEventsPublicRenderXML(ace)
		if renderErr != nil {
			return nil, nil, renderErr
		}
		body.WriteString(rendered)
	}
	grant := strictPrivateEventsPublicGrant(principal)
	body.WriteString(grant)
	body.WriteString(`</D:acl>`)
	grantDocument, err := strictParseXML([]byte(`<D:wrapper xmlns:D="DAV:">` + grant + `</D:wrapper>`))
	if err != nil {
		return nil, nil, err
	}
	grantRoot := strictXMLFirst(grantDocument, davNamespace, "ace")
	if grantRoot == nil {
		return nil, nil, fmt.Errorf("constructed grant has the wrong shape")
	}
	expected = append(expected, strictPrivateEventsPublicCanonical(grantRoot))
	sort.Strings(expected)
	return []byte(body.String()), expected, nil
}

func strictPrivateEventsPublicProperty(t *harness.T, response *strictXMLNode, space, local, label string) (*strictXMLNode, error) {
	success := strictXMLProperty(response, space, local, 200)
	missing := strictXMLProperty(response, space, local, 404)
	if success != nil && missing == nil {
		return success, nil
	}
	if missing != nil && success == nil {
		return nil, &strictPrivateEventsPublicUnavailable{label: label, status: http.StatusNotFound}
	}
	t.Errorf("%s has an invalid {%s}%s propstat shape", label, space, local)
	return nil, fmt.Errorf("%s has an invalid {%s}%s propstat shape", label, space, local)
}

func strictPrivateEventsPublicOwnerPropfind(ctx context.Context, t *harness.T, collection, label string, props ...string) (*strictXMLNode, error) {
	_, response, err := t.Fixtures.Propfind(ctx, strings.TrimPrefix(collection, "/"), "0", false, props...)
	if response != nil {
		strictNoteStatus(t, label, response)
		if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound {
			return nil, &strictPrivateEventsPublicUnavailable{label: label, status: response.Status}
		}
		if response.Status != http.StatusMultiStatus {
			t.Errorf("%s returned HTTP %d", label, response.Status)
			return nil, fmt.Errorf("%s returned HTTP %d", label, response.Status)
		}
	}
	if err != nil {
		return nil, err
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return nil, err
	}
	responseNode := strictXMLResponse(root, collection)
	if responseNode == nil {
		t.Errorf("%s omitted the collection response", label)
		return nil, fmt.Errorf("%s omitted the collection response", label)
	}
	return responseNode, nil
}

func strictPrivateEventsPublicSecondRequest(ctx context.Context, t *harness.T, method, path string, body []byte, headers map[string]string) (*client.Response, error) {
	resolved, err := strictSharingResolvePath(t.Client2, "/", path)
	if err != nil {
		return nil, err
	}
	return t.Client2.Do(ctx, client.Request{Method: method, Path: resolved, Body: body, Headers: headers, NoRedirect: true})
}

func strictPrivateEventsPublicSecondPrincipal(ctx context.Context, t *harness.T, label string) (string, error) {
	basePath, err := strictSharingBasePath(t.Client2)
	if err != nil {
		return "", err
	}
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, "PROPFIND", basePath, dav.PropfindBody(false, "<D:current-user-principal/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, label+" second-principal discovery", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound {
		return "", &strictPrivateEventsPublicUnavailable{label: "second-principal discovery", status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s second-principal discovery returned HTTP %d", label, response.Status)
		return "", fmt.Errorf("second-principal discovery returned HTTP %d", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s second-principal discovery returned malformed XML: %v", label, err)
		return "", err
	}
	responseNode := strictXMLResponse(root, basePath)
	if responseNode == nil {
		t.Errorf("%s second-principal discovery omitted %s", label, basePath)
		return "", fmt.Errorf("second-principal discovery omitted %s", basePath)
	}
	property, err := strictPrivateEventsPublicProperty(t, responseNode, davNamespace, "current-user-principal", label+" second-user principal")
	if err != nil {
		return "", err
	}
	hrefs := strictXMLHrefs(property)
	if len(hrefs) != 1 || strings.TrimSpace(hrefs[0]) == "" {
		t.Errorf("%s second-user principal href count = %d, want 1 nonempty href", label, len(hrefs))
		return "", fmt.Errorf("second-user principal href is invalid")
	}
	return strictSharingResolvePath(t.Client2, "/", hrefs[0])
}

func strictPrivateEventsPublicCollectPrivileges(node *strictXMLNode, names map[string]bool) {
	if node.Name.Space == davNamespace {
		names[node.Name.Local] = true
	}
	for _, child := range node.Children {
		strictPrivateEventsPublicCollectPrivileges(child, names)
	}
}

func strictPrivateEventsPublicPrivilegesRead(ctx context.Context, t *harness.T, path, label string) (strictPrivateEventsPublicPrivileges, error) {
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, "PROPFIND", path, dav.PropfindBody(false, "<D:current-user-privilege-set/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return strictPrivateEventsPublicPrivileges{}, err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound {
		return strictPrivateEventsPublicPrivileges{}, &strictPrivateEventsPublicUnavailable{label: label, status: response.Status}
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d", label, response.Status)
		return strictPrivateEventsPublicPrivileges{}, fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return strictPrivateEventsPublicPrivileges{}, err
	}
	responseNode := strictXMLResponse(root, path)
	if responseNode == nil {
		t.Errorf("%s omitted the resource response", label)
		return strictPrivateEventsPublicPrivileges{}, fmt.Errorf("%s omitted the resource response", label)
	}
	property, err := strictPrivateEventsPublicProperty(t, responseNode, davNamespace, "current-user-privilege-set", label)
	if err != nil {
		return strictPrivateEventsPublicPrivileges{}, err
	}
	result := strictPrivateEventsPublicPrivileges{names: map[string]bool{}}
	seen := map[string]bool{}
	for _, child := range property.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "privilege" {
			t.Errorf("%s contains unexpected {%s}%s", label, child.Name.Space, child.Name.Local)
			return strictPrivateEventsPublicPrivileges{}, fmt.Errorf("%s has an invalid privilege shape", label)
		}
		canonical := strictPrivateEventsPublicCanonical(child)
		if seen[canonical] {
			t.Notef("19j.1a robustness: %s returned a duplicate privilege", label)
		}
		seen[canonical] = true
		result.canonical = append(result.canonical, canonical)
		strictPrivateEventsPublicCollectPrivileges(child, result.names)
	}
	sort.Strings(result.canonical)
	return result, nil
}

func strictPrivateEventsPublicEffective(privileges strictPrivateEventsPublicPrivileges) (bool, bool) {
	read := privileges.names["read"] || privileges.names["all"]
	write := privileges.names["write"] || privileges.names["all"] || privileges.names["bind"] && privileges.names["unbind"] && privileges.names["write-content"] && privileges.names["write-properties"]
	return read, write
}

func strictPrivateEventsPublicExpectACL(ctx context.Context, t *harness.T, collection, label string, expected []string) error {
	response, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, collection, label, "<D:acl/>")
	if err != nil {
		return err
	}
	acl, err := strictPrivateEventsPublicProperty(t, response, davNamespace, "acl", label)
	if err != nil {
		return err
	}
	actual, err := strictPrivateEventsPublicACECanonicals(acl)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("%s changed the ACL baseline", label)
		return fmt.Errorf("%s changed the ACL baseline", label)
	}
	return nil
}

func strictPrivateEventsPublicVerifyState(ctx context.Context, t *harness.T, collection, label string, expectedACL []string, baseline strictPrivateEventsPublicPrivileges) error {
	if err := strictPrivateEventsPublicExpectACL(ctx, t, collection, label+" ACL", expectedACL); err != nil {
		return err
	}
	actual, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, collection, label+" privileges")
	if err != nil {
		var unavailable *strictPrivateEventsPublicUnavailable
		if errors.As(err, &unavailable) {
			t.Errorf("%s made the effective privilege set unavailable", label)
		}
		return err
	}
	read, write := strictPrivateEventsPublicEffective(actual)
	if !read || !write {
		t.Errorf("%s lost effective read or write access", label)
	}
	if !reflect.DeepEqual(actual.canonical, baseline.canonical) {
		t.Errorf("%s changed the effective privilege baseline", label)
	}
	if !read || !write || !reflect.DeepEqual(actual.canonical, baseline.canonical) {
		return fmt.Errorf("%s changed normal ACL privileges", label)
	}
	return nil
}

func strictPrivateEventsPublicCompareBody(t *harness.T, body, expected []byte, access, label string) error {
	want, err := strictPrivateEventsCanonical(expected)
	if err != nil {
		return err
	}
	got, err := strictPrivateEventsCanonical(body)
	if err != nil {
		return strictPrivateEventsFailure(t, "%s returned invalid hierarchical iCalendar data: %v", label, err)
	}
	valid := true
	if got != want {
		t.Errorf("%s changed or filtered hierarchical iCalendar data", label)
		valid = false
	}
	if err := strictPrivateEventsCheckAccess(body, access); err != nil {
		t.Errorf("%s access property: %v", label, err)
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s data differs", label)
	}
	return nil
}

func strictPrivateEventsPublicSecondRead(ctx context.Context, t *harness.T, path string, expected []byte, label string) error {
	response, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodGet, path, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return strictPrivateEventsFailure(t, "%s returned HTTP %d", label, response.Status)
	}
	return strictPrivateEventsPublicCompareBody(t, response.Body, expected, "PUBLIC", label)
}

func strictPrivateEventsPublicRun(ctx context.Context, t *harness.T) error {
	if t.Client2 == nil {
		return fmt.Errorf("19j.1a second user is unavailable: %w", fixtures.ErrUnsupported)
	}
	calendar := mkCal(ctx, t, "strict-private-events-public", "VEVENT")
	collection := "/" + calendar
	secondPrincipal, err := strictPrivateEventsPublicSecondPrincipal(ctx, t, "19j.1a")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	initial, err := strictPrivateEventsPublicOwnerPropfind(ctx, t, collection, "19j.1a owner and ACL baseline", "<D:owner/>", "<D:acl/>")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	owner, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "owner", "19j.1a DAV:owner")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	acl, err := strictPrivateEventsPublicProperty(t, initial, davNamespace, "acl", "19j.1a DAV:acl baseline")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	ownerHrefs := strictXMLHrefs(owner)
	if len(ownerHrefs) != 1 {
		return strictPrivateEventsFailure(t, "19j.1a DAV:owner href count = %d, want 1", len(ownerHrefs))
	}
	ownerPrincipal, err := strictSharingResolvePath(t.Client, collection, ownerHrefs[0])
	if err != nil {
		return err
	}
	currentPrincipal, err := strictSharingResolvePath(t.Client, "/", t.Feats.CurrentPrincipal)
	if err != nil {
		return err
	}
	if ownerPrincipal != currentPrincipal {
		return strictPrivateEventsFailure(t, "19j.1a fixture owner = %s, current principal = %s", ownerPrincipal, currentPrincipal)
	}
	if secondPrincipal == ownerPrincipal {
		return strictPrivateEventsFailure(t, "19j.1a second user is the fixture owner")
	}
	aclBody, expectedACL, err := strictPrivateEventsPublicACLRequest(acl, secondPrincipal)
	if err != nil {
		t.Errorf("19j.1a could not construct the ACL grant: %v", err)
		return err
	}
	aclResponse, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(collection, "/"), aclBody, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("19j.1a ACL grant returned HTTP %d", aclResponse.Status)
	if aclResponse.Status == http.StatusForbidden || aclResponse.Status == http.StatusMethodNotAllowed || aclResponse.Status == http.StatusConflict || aclResponse.Status == http.StatusNotImplemented {
		return fmt.Errorf("19j.1a ACL fixture returned HTTP %d: %w", aclResponse.Status, fixtures.ErrUnsupported)
	}
	if aclResponse.Status != http.StatusOK && aclResponse.Status != http.StatusNoContent {
		return strictPrivateEventsFailure(t, "19j.1a ACL grant returned HTTP %d", aclResponse.Status)
	}
	if err := strictPrivateEventsPublicExpectACL(ctx, t, collection, "19j.1a ACL grant read-back", expectedACL); err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	baseline, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, collection, "19j.1a second-user baseline privileges")
	if err != nil {
		return strictPrivateEventsPublicSetupError(err)
	}
	read, write := strictPrivateEventsPublicEffective(baseline)
	if !read || !write {
		return strictPrivateEventsFailure(t, "19j.1a ACL grant did not provide effective read and write privileges")
	}
	readPath := calendar + "/public-read.ics"
	readAbsolute := "/" + readPath
	if err := strictNotificationAbsent(ctx, t.Client, readAbsolute); err != nil {
		return err
	}
	readBody := strictPrivateEventsDocument(t.Fixtures.Path("private-events-public-read")+"@caldavtest.local", "PUBLIC")
	t.Fixtures.Track(readPath)
	created, err := t.Fixtures.Request(ctx, http.MethodPut, readPath, readBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("19j.1a owner PUBLIC create returned HTTP %d", created.Status)
	if created.Status < 200 || created.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.1a owner PUBLIC create returned HTTP %d", created.Status)
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, readAbsolute, readBody, "PUBLIC", "19j.1a owner read fixture"); err != nil {
		return err
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, collection, "19j.1a after owner PUBLIC create", expectedACL, baseline); err != nil {
		return err
	}
	if err := strictPrivateEventsPublicSecondRead(ctx, t, readAbsolute, readBody, "19j.1a non-owner PUBLIC GET"); err != nil {
		return err
	}
	objectPrivileges, err := strictPrivateEventsPublicPrivilegesRead(ctx, t, readAbsolute, "19j.1a non-owner object privileges")
	if err != nil {
		var unavailable *strictPrivateEventsPublicUnavailable
		if errors.As(err, &unavailable) {
			t.Errorf("19j.1a PUBLIC object made the effective privilege set unavailable")
		}
		return err
	}
	read, write = strictPrivateEventsPublicEffective(objectPrivileges)
	if !read || !write {
		return strictPrivateEventsFailure(t, "19j.1a PUBLIC object did not retain normal read and write privileges")
	}
	writePath := calendar + "/public-write.ics"
	writeAbsolute := "/" + writePath
	if err := strictNotificationAbsent(ctx, t.Client, writeAbsolute); err != nil {
		return err
	}
	writeBody := strictPrivateEventsDocument(t.Fixtures.Path("private-events-public-write")+"@caldavtest.local", "PUBLIC")
	t.Fixtures.Track(writePath)
	secondCreated, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodPut, writeAbsolute, writeBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("19j.1a non-owner PUBLIC create returned HTTP %d", secondCreated.Status)
	if secondCreated.Status < 200 || secondCreated.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.1a non-owner PUBLIC create returned HTTP %d", secondCreated.Status)
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, writeAbsolute, writeBody, "PUBLIC", "19j.1a owner read of non-owner create"); err != nil {
		return err
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, collection, "19j.1a after non-owner PUBLIC create", expectedACL, baseline); err != nil {
		return err
	}
	updatedBody := []byte(strings.Replace(string(writeBody), "\r\nEND:VEVENT", "\r\nX-WRITE-MARKER:normal-acl-write\r\nEND:VEVENT", 1))
	if !strings.Contains(string(updatedBody), "X-WRITE-MARKER:normal-acl-write") {
		return fmt.Errorf("19j.1a could not construct the overwrite marker")
	}
	secondUpdated, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodPut, writeAbsolute, updatedBody, map[string]string{"Content-Type": "text/calendar; charset=utf-8"})
	if err != nil {
		return err
	}
	t.Notef("19j.1a non-owner PUBLIC overwrite returned HTTP %d", secondUpdated.Status)
	if secondUpdated.Status < 200 || secondUpdated.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.1a non-owner PUBLIC overwrite returned HTTP %d", secondUpdated.Status)
	}
	if err := strictPrivateEventsOwnerRead(ctx, t, writeAbsolute, updatedBody, "PUBLIC", "19j.1a owner read of non-owner overwrite"); err != nil {
		return err
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, collection, "19j.1a after non-owner PUBLIC overwrite", expectedACL, baseline); err != nil {
		return err
	}
	deleted, err := strictPrivateEventsPublicSecondRequest(ctx, t, http.MethodDelete, writeAbsolute, nil, nil)
	if err != nil {
		return err
	}
	t.Notef("19j.1a non-owner PUBLIC DELETE returned HTTP %d", deleted.Status)
	if deleted.Status < 200 || deleted.Status >= 300 {
		return strictPrivateEventsFailure(t, "19j.1a non-owner PUBLIC DELETE returned HTTP %d", deleted.Status)
	}
	if err := strictNotificationAbsent(ctx, t.Client, writeAbsolute); err != nil {
		return strictPrivateEventsFailure(t, "19j.1a non-owner PUBLIC DELETE left the object accessible: %v", err)
	}
	if err := strictPrivateEventsPublicVerifyState(ctx, t, collection, "19j.1a after non-owner PUBLIC DELETE", expectedACL, baseline); err != nil {
		return err
	}
	members, err := strictSharingSchedulingMembers(ctx, t.Client, collection)
	if err != nil {
		return err
	}
	if len(members) != 1 || !members[readAbsolute] {
		t.Errorf("19j.1a final collection membership = %v, want only %s", members, readAbsolute)
		return fmt.Errorf("19j.1a final collection membership differs")
	}
	t.Notef("19j.1a completed unfiltered non-owner PUBLIC GET plus normal-ACL create, overwrite, and DELETE with unchanged ACL and privilege baselines")
	return nil
}

func strictPrivateEventsPublicCase() harness.Case {
	return harness.Case{
		ID: "19j.1a-public-normal-acls", Group: "private-events", Kind: harness.Positive,
		Requires: []string{"calendar-access", "calendarserver-private-events", "acl"}, RequiresFunc: strictPrivateEventsPublicRequired,
		SkipDetail: "calendar access, ACL, second user, current principal, or calendarserver-private-events not advertised",
		Run:        strictPrivateEventsPublicRun,
	}
}
