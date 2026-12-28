package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictVersionLifecycleCaseID = "19c.7-version-lifecycle-properties"

type strictVersionLifecycleResource struct {
	path   string
	target *strictXMLNode
}

func strictVersionLifecycleResolve(cl *client.Client, base *url.URL, href string) (*url.URL, bool, error) {
	reference, err := url.Parse(strings.TrimSpace(href))
	if err != nil {
		return nil, false, fmt.Errorf("invalid href %q: %v", href, err)
	}
	resolved := base.ResolveReference(reference)
	root, err := url.Parse(cl.Root())
	if err != nil {
		return nil, false, err
	}
	if resolved.Scheme != "http" && resolved.Scheme != "https" || resolved.Host == "" || resolved.User != nil || resolved.Fragment != "" || resolved.RawQuery != "" || resolved.ForceQuery {
		return nil, false, fmt.Errorf("unsafe version lifecycle href %q", href)
	}
	return resolved, resolved.Scheme == root.Scheme && resolved.Host == root.Host, nil
}

func strictVersionLifecycleResourceBase(cl *client.Client, resource string) (*url.URL, error) {
	base, err := url.Parse(cl.Base())
	if err != nil {
		return nil, err
	}
	reference, err := url.Parse(resource)
	if err != nil {
		return nil, err
	}
	return base.ResolveReference(reference), nil
}

func strictVersionLifecyclePath(cl *client.Client, resource, href string) (string, error) {
	base, err := strictVersionLifecycleResourceBase(cl, resource)
	if err != nil {
		return "", err
	}
	resolved, sameOrigin, err := strictVersionLifecycleResolve(cl, base, href)
	if err != nil {
		return "", err
	}
	if !sameOrigin {
		return "", strictACEvaluationSkipf("cross-origin version lifecycle href %q was not dereferenced", href)
	}
	if resolved.Path == "" {
		return "", fmt.Errorf("empty version lifecycle href %q", href)
	}
	return strictPrincipalMatchPath(resolved.EscapedPath()), nil
}

func strictVersionLifecycleRequireProperty(response *strictXMLNode, space, local string, allowed ...int) (*strictXMLNode, int, error) {
	node, status, err := strictACEvaluationRequireProperty(response, space, local, allowed...)
	if strictACEvaluationIsSkip(err) {
		return node, status, fmt.Errorf("%s", err)
	}
	return node, status, err
}

func strictVersionLifecycleRead(ctx context.Context, t *harness.T, path, label string, properties ...string) (*strictVersionLifecycleResource, error) {
	seen := map[string]bool{}
	requested := []string{"<D:resourcetype/>", `<X:color xmlns:X="` + testNamespace + `"/>`}
	for _, property := range append([]string{"resourcetype", "color"}, properties...) {
		if seen[property] {
			continue
		}
		seen[property] = true
		if property != "resourcetype" && property != "color" {
			requested = append(requested, "<D:"+property+"/>")
		}
	}
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, requested...), Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	target, err := strictACEvaluationResponse(t, t.Client, response, path, label)
	if strictACEvaluationIsSkip(err) {
		return nil, fmt.Errorf("%s", err)
	}
	if err != nil {
		return nil, err
	}
	if _, _, err := strictVersionLifecycleRequireProperty(target, davNamespace, "resourcetype", http.StatusOK); err != nil {
		return nil, err
	}
	if _, _, err := strictVersionLifecycleRequireProperty(target, testNamespace, "color", http.StatusOK, http.StatusNotFound); err != nil {
		return nil, err
	}
	for _, property := range properties {
		if property == "resourcetype" || property == "color" {
			continue
		}
		if _, _, err := strictVersionLifecycleRequireProperty(target, davNamespace, property, http.StatusOK, http.StatusNotFound); err != nil {
			return nil, err
		}
	}
	return &strictVersionLifecycleResource{path: strictPrincipalMatchPath(path), target: target}, nil
}

func strictVersionLifecycleProperty(resource *strictVersionLifecycleResource, space, local string, allowed ...int) (*strictXMLNode, error) {
	node, _, err := strictVersionLifecycleRequireProperty(resource.target, space, local, allowed...)
	return node, err
}

func strictVersionLifecycleHrefs(cl *client.Client, resource *strictVersionLifecycleResource, local string) ([]string, error) {
	node, err := strictVersionLifecycleProperty(resource, davNamespace, local, http.StatusOK)
	if err != nil {
		return nil, err
	}
	if node == nil || strings.TrimSpace(node.Text) != "" {
		return nil, fmt.Errorf("DAV:%s contains character data", local)
	}
	values := []string{}
	seen := map[string]bool{}
	for _, child := range node.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || len(child.Children) != 0 || strings.TrimSpace(child.Text) == "" {
			return nil, fmt.Errorf("DAV:%s requires only nonempty DAV:href children", local)
		}
		value, err := strictVersionLifecyclePath(cl, resource.path, child.Text)
		if err != nil {
			return nil, err
		}
		if seen[value] {
			return nil, fmt.Errorf("DAV:%s contains duplicate href %s", local, value)
		}
		seen[value] = true
		values = append(values, value)
	}
	sort.Strings(values)
	return values, nil
}

func strictVersionLifecycleHref(cl *client.Client, resource *strictVersionLifecycleResource, local string) (string, error) {
	values, err := strictVersionLifecycleHrefs(cl, resource, local)
	if err != nil {
		return "", err
	}
	if len(values) != 1 {
		return "", fmt.Errorf("DAV:%s contains %d hrefs, want exactly one", local, len(values))
	}
	return values[0], nil
}

func strictVersionLifecycleAbsent(resource *strictVersionLifecycleResource, local string) error {
	_, err := strictVersionLifecycleProperty(resource, davNamespace, local, http.StatusNotFound)
	return err
}

func strictVersionLifecycleExpectHrefs(cl *client.Client, resource *strictVersionLifecycleResource, local string, expected ...string) error {
	actual, err := strictVersionLifecycleHrefs(cl, resource, local)
	if err != nil {
		return err
	}
	canonical := append([]string(nil), expected...)
	sort.Strings(canonical)
	if !reflectDeepEqualStringSlice(actual, canonical) {
		return fmt.Errorf("DAV:%s hrefs = %v, want %v", local, actual, canonical)
	}
	return nil
}

func reflectDeepEqualStringSlice(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func strictVersionLifecycleName(resource *strictVersionLifecycleResource) (string, error) {
	node, err := strictVersionLifecycleProperty(resource, davNamespace, "version-name", http.StatusOK)
	if err != nil {
		return "", err
	}
	if len(node.Children) != 0 || strings.TrimSpace(node.Text) == "" {
		return "", fmt.Errorf("DAV:version-name requires nonempty character data")
	}
	return node.Text, nil
}

func strictVersionLifecycleColor(resource *strictVersionLifecycleResource) (string, error) {
	node, err := strictVersionLifecycleProperty(resource, testNamespace, "color", http.StatusOK)
	if err != nil {
		return "", err
	}
	if len(node.Children) != 0 {
		return "", fmt.Errorf("dead color property contains child elements")
	}
	return node.Text, nil
}

func strictVersionLifecycleResourceType(resource *strictVersionLifecycleResource) (string, error) {
	node, err := strictVersionLifecycleProperty(resource, davNamespace, "resourcetype", http.StatusOK)
	if err != nil {
		return "", err
	}
	return strictPrivateEventsPublicCanonical(node), nil
}

func strictVersionLifecycleHistoryType(resource *strictVersionLifecycleResource) error {
	node, err := strictVersionLifecycleProperty(resource, davNamespace, "resourcetype", http.StatusOK)
	if err != nil {
		return err
	}
	if len(node.Children) != 1 || node.Children[0].Name.Space != davNamespace || node.Children[0].Name.Local != "version-history" || len(node.Children[0].Children) != 0 {
		return fmt.Errorf("version history resourcetype is not exactly DAV:version-history")
	}
	return nil
}

func strictVersionLifecycleFork(resource *strictVersionLifecycleResource, local string) (string, error) {
	node, err := strictVersionLifecycleProperty(resource, davNamespace, local, http.StatusOK)
	if err != nil {
		return "", err
	}
	markers := 0
	for _, child := range node.Children {
		if child.Name.Space == davNamespace && (child.Name.Local == "discouraged" || child.Name.Local == "forbidden") {
			markers++
			if len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
				return "", fmt.Errorf("DAV:%s marker is not empty", child.Name.Local)
			}
		}
	}
	if markers > 1 {
		return "", fmt.Errorf("DAV:%s contains %d fork markers, want at most one", local, markers)
	}
	return strictPrivateEventsPublicCanonical(node), nil
}

func strictVersionLifecycleResponseBody(response *client.Response, local string) error {
	if len(strings.TrimSpace(string(response.Body))) == 0 {
		return nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed %s response body: %v", local, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != local {
		return fmt.Errorf("response body root is not DAV:%s", local)
	}
	return nil
}

func strictVersionLifecyclePrefixMatch(path string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if prefix == "/" || path == prefix || strings.HasPrefix(path, strings.TrimRight(prefix, "/")+"/") {
			return true
		}
	}
	return false
}
