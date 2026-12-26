package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictParentPropertyValue struct {
	node   *strictXMLNode
	status int
}

type strictParentCollection struct {
	id    string
	paths []string
}

type strictParentEntry struct {
	collectionID string
	segment      string
}

func strictParentPropfind(ctx context.Context, t *harness.T, path string, allprop bool, property string) (*client.Response, *strictXMLNode, error) {
	var body []byte
	if allprop {
		body = dav.PropfindBody(true)
	} else {
		body = dav.PropfindBody(false, "<D:"+property+"/>")
	}
	response, err := strictBindRequest(ctx, t, "PROPFIND", path, body)
	if err != nil {
		return nil, nil, err
	}
	strictNoteStatus(t, "19g.3a PROPFIND "+path, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19g.3a PROPFIND %s returned HTTP %d, want 207", path, response.Status)
		return nil, nil, fmt.Errorf("19g.3a PROPFIND %s returned HTTP %d", path, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("19g.3a PROPFIND %s returned malformed XML: %v", path, err)
		return nil, nil, fmt.Errorf("19g.3a PROPFIND %s returned malformed XML: %w", path, err)
	}
	responseNode := strictXMLResponse(root, "/"+strings.TrimPrefix(path, "/"))
	if responseNode == nil {
		t.Errorf("19g.3a PROPFIND %s omitted its response", path)
		return nil, nil, fmt.Errorf("19g.3a PROPFIND %s omitted its response", path)
	}
	return response, responseNode, nil
}

func strictParentPropertyValues(responseNode *strictXMLNode, name string) ([]strictParentPropertyValue, error) {
	var values []strictParentPropertyValue
	for _, propstat := range strictXMLChildren(responseNode, davNamespace, "propstat") {
		status, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			return nil, err
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		for _, child := range strictXMLChildren(prop, davNamespace, name) {
			values = append(values, strictParentPropertyValue{node: child, status: status})
		}
	}
	return values, nil
}

func strictParentOptionalProperty(t *harness.T, responseNode *strictXMLNode, name, label string) (*strictXMLNode, bool, error) {
	values, err := strictParentPropertyValues(responseNode, name)
	if err != nil {
		t.Errorf("19g.3a %s has malformed propstat status: %v", label, err)
		return nil, false, fmt.Errorf("19g.3a %s has malformed propstat status: %w", label, err)
	}
	var property *strictXMLNode
	for _, value := range values {
		switch value.status {
		case http.StatusOK:
			if property != nil {
				t.Errorf("19g.3a %s returned multiple successful DAV:%s properties", label, name)
				return nil, false, fmt.Errorf("19g.3a %s returned multiple successful DAV:%s properties", label, name)
			}
			property = value.node
		case http.StatusNotFound:
		default:
			t.Errorf("19g.3a %s returned DAV:%s with HTTP %d", label, name, value.status)
			return nil, false, fmt.Errorf("19g.3a %s returned DAV:%s with HTTP %d", label, name, value.status)
		}
	}
	return property, property != nil, nil
}

func strictParentResourceID(ctx context.Context, t *harness.T, path string) (string, error) {
	_, responseNode, err := strictParentPropfind(ctx, t, path, false, "resource-id")
	if err != nil {
		return "", err
	}
	values, err := strictParentPropertyValues(responseNode, "resource-id")
	if err != nil {
		t.Errorf("19g.3a resource-id PROPFIND %s has malformed propstat status: %v", path, err)
		return "", fmt.Errorf("19g.3a resource-id PROPFIND %s has malformed propstat status: %w", path, err)
	}
	if len(values) != 1 || values[0].status != http.StatusOK {
		t.Errorf("19g.3a PROPFIND %s omitted one successful DAV:resource-id", path)
		return "", fmt.Errorf("19g.3a PROPFIND %s omitted one successful DAV:resource-id", path)
	}
	hrefs := strictXMLChildren(values[0].node, davNamespace, "href")
	if len(hrefs) != 1 {
		t.Errorf("19g.3a DAV:resource-id on %s has %d href children, want 1", path, len(hrefs))
		return "", fmt.Errorf("19g.3a DAV:resource-id on %s has %d href children", path, len(hrefs))
	}
	identifier := strictXMLText(hrefs[0])
	parsed, parseErr := url.Parse(identifier)
	if identifier == "" || parseErr != nil || !parsed.IsAbs() || parsed.Scheme == "" || strings.ContainsAny(identifier, " \t\r\n") {
		t.Errorf("19g.3a DAV:resource-id on %s = %q, want an absolute URI", path, identifier)
		return "", fmt.Errorf("19g.3a DAV:resource-id on %s is not an absolute URI", path)
	}
	return identifier, nil
}

func strictParentExpectID(ctx context.Context, t *harness.T, path, want, label string) error {
	got, err := strictParentResourceID(ctx, t, path)
	if err != nil {
		return fmt.Errorf("19g.3a %s: %w", label, err)
	}
	if got != want {
		t.Errorf("19g.3a %s resource-id = %q, want %q", label, got, want)
		return fmt.Errorf("19g.3a %s changed resource identity", label)
	}
	return nil
}

func strictParentOptions(ctx context.Context, t *harness.T, path string) (bool, error) {
	response, err := t.Fixtures.Options(ctx, path)
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, "19g.3a OPTIONS "+path, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("19g.3a OPTIONS %s returned HTTP %d, want 2xx", path, response.Status)
		return false, fmt.Errorf("19g.3a OPTIONS %s returned HTTP %d", path, response.Status)
	}
	return strictHeaderToken(response.Headers, "DAV", "bind"), nil
}

func strictParentPut(ctx context.Context, t *harness.T, path string, body []byte) error {
	t.Fixtures.Track(path)
	response, err := t.Fixtures.Request(ctx, http.MethodPut, path, body, map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.3a PUT "+path, response)
	if response.Status == http.StatusCreated {
		return nil
	}
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType:
		return fmt.Errorf("19g.3a fixture PUT %s returned HTTP %d: %w", path, response.Status, fixtures.ErrUnsupported)
	default:
		t.Errorf("19g.3a PUT %s returned HTTP %d, want 201", path, response.Status)
		return fmt.Errorf("19g.3a PUT %s returned HTTP %d", path, response.Status)
	}
}

func strictParentBind(ctx context.Context, t *harness.T, collection, segment, source string) error {
	destination := collection + "/" + segment
	t.Fixtures.Track(destination)
	body := []byte(`<?xml version="1.0"?><D:bind xmlns:D="DAV:"><D:segment>` + strictBindXMLEscape(segment) + `</D:segment><D:href>` + strictBindXMLEscape("/"+strings.TrimPrefix(source, "/")) + `</D:href></D:bind>`)
	response, err := strictBindRequest(ctx, t, "BIND", collection, body)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19g.3a BIND "+destination, response)
	if response.Status == http.StatusCreated {
		return nil
	}
	switch response.Status {
	case http.StatusBadRequest, http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
		return fmt.Errorf("19g.3a binding fixture %s returned HTTP %d: %w", destination, response.Status, fixtures.ErrUnsupported)
	default:
		t.Errorf("19g.3a BIND %s returned HTTP %d, want 201 for a new binding", destination, response.Status)
		return fmt.Errorf("19g.3a BIND %s returned HTTP %d", destination, response.Status)
	}
}

func strictParentAllprop(ctx context.Context, t *harness.T, path string) error {
	_, responseNode, err := strictParentPropfind(ctx, t, path, true, "")
	if err != nil {
		return err
	}
	for _, name := range []string{"resource-id", "parent-set"} {
		values, err := strictParentPropertyValues(responseNode, name)
		if err != nil {
			t.Errorf("19g.3a allprop %s has malformed propstat status: %v", path, err)
			return fmt.Errorf("19g.3a allprop %s has malformed propstat status: %w", path, err)
		}
		for _, value := range values {
			if value.status == http.StatusOK {
				t.Notef("SHOULD NOT: 19g.3a allprop included DAV:%s", name)
			}
		}
	}
	return nil
}

func strictParentPort(value *url.URL) string {
	if port := value.Port(); port != "" {
		return port
	}
	switch strings.ToLower(value.Scheme) {
	case "http":
		return "80"
	case "https":
		return "443"
	default:
		return ""
	}
}

func strictParentSameOrigin(left, right *url.URL) bool {
	return left != nil && right != nil && strings.EqualFold(left.Scheme, right.Scheme) && strings.EqualFold(left.Hostname(), right.Hostname()) && strictParentPort(left) == strictParentPort(right)
}

func strictParentSafeHref(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "<redacted-href>"
	}
	return strings.TrimSpace(raw)
}

func strictParentResolveHref(response *client.Response, raw string) (*url.URL, error) {
	if response == nil || response.URL == nil {
		return nil, fmt.Errorf("response URL is unavailable")
	}
	reference, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid href")
	}
	resolved := response.URL.ResolveReference(reference)
	if resolved.Scheme != "http" && resolved.Scheme != "https" || resolved.Host == "" || resolved.User != nil || !strictParentSameOrigin(resolved, response.URL) {
		return nil, fmt.Errorf("href is not a same-origin HTTP(S) URL")
	}
	if resolved.RawQuery != "" || resolved.Fragment != "" {
		return nil, fmt.Errorf("href contains a query or fragment")
	}
	return resolved, nil
}

func strictParentCollectionID(ctx context.Context, t *harness.T, response *client.Response, raw string, collections []strictParentCollection) (string, error) {
	safeHref := strictParentSafeHref(raw)
	resolved, err := strictParentResolveHref(response, raw)
	if err != nil {
		t.Errorf("19g.3a invalid parent href %q: %v", safeHref, err)
		return "", fmt.Errorf("19g.3a invalid parent href %q: %w", safeHref, err)
	}
	for _, collection := range collections {
		for _, candidate := range collection.paths {
			if strictSameHref(resolved.String(), "/"+strings.TrimPrefix(candidate, "/")) {
				return collection.id, nil
			}
		}
	}
	path := strings.TrimPrefix(resolved.EscapedPath(), "/")
	identifier, err := strictParentResourceID(ctx, t, path)
	if err != nil {
		t.Errorf("19g.3a cannot verify parent href %q: %v", safeHref, err)
		return "", fmt.Errorf("19g.3a cannot verify parent href %q: %w", safeHref, err)
	}
	for _, collection := range collections {
		if identifier == collection.id {
			return collection.id, nil
		}
	}
	t.Errorf("19g.3a parent href %q identifies unexpected collection %q", safeHref, identifier)
	return "", fmt.Errorf("19g.3a parent href %q identifies an unexpected collection", safeHref)
}

func strictParentReadEntries(ctx context.Context, t *harness.T, path string, collections []strictParentCollection) ([]strictParentEntry, bool, error) {
	response, responseNode, err := strictParentPropfind(ctx, t, path, false, "parent-set")
	if err != nil {
		return nil, false, err
	}
	property, present, err := strictParentOptionalProperty(t, responseNode, "parent-set", "parent-set PROPFIND "+path)
	if err != nil || !present {
		return nil, present, err
	}
	if strings.TrimSpace(property.Text) != "" {
		t.Errorf("19g.3a parent-set on %s contains unexpected character data", path)
		return nil, false, fmt.Errorf("19g.3a parent-set on %s contains unexpected character data", path)
	}
	for _, child := range property.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "parent" {
			t.Errorf("19g.3a parent-set on %s contains unexpected element {%s}%s", path, child.Name.Space, child.Name.Local)
			return nil, false, fmt.Errorf("19g.3a parent-set on %s contains an unexpected element", path)
		}
	}
	var entries []strictParentEntry
	for index, parent := range strictXMLChildren(property, davNamespace, "parent") {
		if len(parent.Children) != 2 || parent.Children[0].Name.Space != davNamespace || parent.Children[0].Name.Local != "href" || parent.Children[1].Name.Space != davNamespace || parent.Children[1].Name.Local != "segment" {
			t.Errorf("19g.3a parent %d on %s does not contain exactly href followed by segment", index, path)
			return nil, false, fmt.Errorf("19g.3a parent %d on %s has an invalid shape", index, path)
		}
		href := strictXMLText(parent.Children[0])
		segment := strictXMLText(parent.Children[1])
		if href == "" || segment == "" || strings.Contains(segment, "/") || segment == "." || segment == ".." {
			t.Errorf("19g.3a parent %d on %s has invalid href %q or segment %q", index, path, strictParentSafeHref(href), segment)
			return nil, false, fmt.Errorf("19g.3a parent %d on %s has an invalid href or segment", index, path)
		}
		collectionID, err := strictParentCollectionID(ctx, t, response, href, collections)
		if err != nil {
			return nil, false, err
		}
		entries = append(entries, strictParentEntry{collectionID: collectionID, segment: segment})
	}
	return entries, true, nil
}

func strictParentValidateEntries(t *harness.T, label string, got, want []strictParentEntry) error {
	type key struct {
		collectionID string
		segment      string
	}
	wantSet := make(map[key]bool, len(want))
	for _, entry := range want {
		wantSet[key{entry.collectionID, entry.segment}] = true
	}
	seen := make(map[key]int, len(got))
	valid := true
	for _, entry := range got {
		entryKey := key{entry.collectionID, entry.segment}
		if !wantSet[entryKey] {
			t.Errorf("19g.3a %s contains unexpected binding collection=%q segment=%q", label, entry.collectionID, entry.segment)
			valid = false
			continue
		}
		seen[entryKey]++
		if seen[entryKey] > 1 {
			t.Errorf("19g.3a %s contains duplicate binding collection=%q segment=%q", label, entry.collectionID, entry.segment)
			valid = false
		}
	}
	for _, entry := range want {
		entryKey := key{entry.collectionID, entry.segment}
		if seen[entryKey] == 0 {
			t.Errorf("19g.3a %s omitted binding collection=%q segment=%q", label, entry.collectionID, entry.segment)
			valid = false
		}
	}
	if len(got) != len(want) {
		t.Errorf("19g.3a %s contains %d entries, want %d", label, len(got), len(want))
		valid = false
	}
	if !valid {
		return fmt.Errorf("19g.3a %s does not match the complete logical binding set", label)
	}
	return nil
}

func strictParentRun(ctx context.Context, t *harness.T) error {
	root := davCol(t, "strict-parent-root")
	container := root + "/container"
	containerAlias := root + "/container-alias"
	other := root + "/other"
	for _, collection := range []string{root, container, other} {
		if err := t.Fixtures.MKCOL(ctx, collection); err != nil {
			return err
		}
	}
	for _, collection := range []string{root, container, other} {
		advertised, err := strictParentOptions(ctx, t, collection)
		if err != nil {
			return err
		}
		if !advertised {
			return harness.NotApplicablef("19g.3a OPTIONS %s does not advertise DAV: bind", collection)
		}
	}
	if err := strictParentBind(ctx, t, root, "container-alias", container); err != nil {
		return err
	}
	resource := container + "/x.txt"
	if err := strictParentPut(ctx, t, resource, []byte("parent-set-resource\n")); err != nil {
		return err
	}
	if err := strictParentBind(ctx, t, container, "y.txt", resource); err != nil {
		return err
	}
	if err := strictParentBind(ctx, t, other, "z.txt", resource); err != nil {
		return err
	}
	containerID, err := strictParentResourceID(ctx, t, container)
	if err != nil {
		return err
	}
	if err := strictParentExpectID(ctx, t, containerAlias, containerID, "collection alias"); err != nil {
		return err
	}
	otherID, err := strictParentResourceID(ctx, t, other)
	if err != nil {
		return err
	}
	if containerID == otherID {
		t.Errorf("19g.3a distinct collections returned the same DAV:resource-id %q", containerID)
		return fmt.Errorf("19g.3a distinct collections share a resource identifier")
	}
	resourceID, err := strictParentResourceID(ctx, t, resource)
	if err != nil {
		return err
	}
	if resourceID == containerID || resourceID == otherID {
		t.Errorf("19g.3a resource and collection returned the same DAV:resource-id %q", resourceID)
		return fmt.Errorf("19g.3a resource and collection share a resource identifier")
	}
	aliasResource := containerAlias + "/x.txt"
	for _, item := range []struct {
		path  string
		label string
	}{{aliasResource, "resource through collection alias"}, {container + "/y.txt", "second segment"}, {other + "/z.txt", "second collection binding"}} {
		if err := strictParentExpectID(ctx, t, item.path, resourceID, item.label); err != nil {
			return err
		}
	}
	if err := strictParentAllprop(ctx, t, resource); err != nil {
		return err
	}
	collections := []strictParentCollection{{id: containerID, paths: []string{container, containerAlias}}, {id: otherID, paths: []string{other}}}
	want := []strictParentEntry{{collectionID: containerID, segment: "x.txt"}, {collectionID: containerID, segment: "y.txt"}, {collectionID: otherID, segment: "z.txt"}}
	entries, present, err := strictParentReadEntries(ctx, t, resource, collections)
	if err != nil {
		return err
	}
	if !present {
		return harness.NotApplicablef("19g.3a optional DAV:parent-set is not maintained")
	}
	if err := strictParentValidateEntries(t, "original parent-set", entries, want); err != nil {
		return err
	}
	aliasEntries, present, err := strictParentReadEntries(ctx, t, aliasResource, collections)
	if err != nil {
		return err
	}
	if !present {
		t.Errorf("19g.3a parent-set disappeared through collection alias %s", aliasResource)
		return fmt.Errorf("19g.3a parent-set disappeared through collection alias")
	}
	if err := strictParentValidateEntries(t, "collection-alias parent-set", aliasEntries, want); err != nil {
		return err
	}
	return nil
}

func registerStrictBindParent(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-bind-parent",
		Cases: []harness.Case{
			{
				ID: "19g.3a-parent-set-discovery", Group: "strict-bind-parent", Kind: harness.Positive,
				Requires: []string{"bind"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasBind },
				SkipDetail: "bind is not advertised",
				Run:        strictParentRun,
			},
		},
	})
}
