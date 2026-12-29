package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictVersionWrongStateCaseID = "19c.9-wrong-state-lifecycle-matrix"

type strictWrongStatePropertyKey struct {
	space string
	local string
}

type strictWrongStateProperty struct {
	status int
	value  string
}

type strictWrongStateResource struct {
	properties map[strictWrongStatePropertyKey]strictWrongStateProperty
	bodyStatus int
	body       []byte
	members    map[string]string
}

type strictWrongStateResourceSpec struct {
	path            string
	body            bool
	members         bool
	extraProperties []string
}

var strictWrongStatePropertyNames = []string{
	"auto-version", "checked-in", "checked-out", "predecessor-set", "successor-set", "checkout-set",
	"version-name", "version-history", "version-set", "root-version", "checkout-fork", "checkin-fork",
	"lockdiscovery", "supportedlock", "eclipsed-set", "version-controlled-binding-set",
}

func strictWrongStateCanonical(cl *client.Client, resourcePath string, node *strictXMLNode) (string, error) {
	return strictWrongStateCanonicalParent(cl, resourcePath, node, "")
}

func strictWrongStateCanonicalParent(cl *client.Client, resourcePath string, node *strictXMLNode, parent string) (string, error) {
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
	if node.Name.Space == davNamespace && node.Name.Local == "href" && parent != "locktoken" {
		value, err := strictVersionLifecyclePath(cl, resourcePath, node.Text)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&builder, "%q", value)
	} else if strings.TrimSpace(node.Text) != "" {
		fmt.Fprintf(&builder, "%q", node.Text)
	}
	children := make([]string, 0, len(node.Children))
	for _, child := range node.Children {
		value, err := strictWrongStateCanonicalParent(cl, resourcePath, child, node.Name.Local)
		if err != nil {
			return "", err
		}
		children = append(children, value)
	}
	sort.Strings(children)
	for _, child := range children {
		builder.WriteString(child)
	}
	builder.WriteString(">")
	return builder.String(), nil
}

func strictWrongStateCaptureResource(ctx context.Context, t *harness.T, spec strictWrongStateResourceSpec, label string) (strictWrongStateResource, error) {
	names := append(append([]string{}, strictWrongStatePropertyNames...), spec.extraProperties...)
	resource, err := strictVersionLifecycleRead(ctx, t, spec.path, label, names...)
	if err != nil {
		return strictWrongStateResource{}, err
	}
	result := strictWrongStateResource{properties: map[strictWrongStatePropertyKey]strictWrongStateProperty{}}
	properties := append([]strictWrongStatePropertyKey{{space: davNamespace, local: "resourcetype"}, {space: testNamespace, local: "color"}}, []strictWrongStatePropertyKey{}...)
	for _, local := range names {
		properties = append(properties, strictWrongStatePropertyKey{space: davNamespace, local: local})
	}
	for _, key := range properties {
		node, status, err := strictVersionLifecycleRequireProperty(resource.target, key.space, key.local, http.StatusOK, http.StatusNotFound)
		if err != nil {
			return strictWrongStateResource{}, err
		}
		property := strictWrongStateProperty{status: status}
		if status == http.StatusOK {
			property.value, err = strictWrongStateCanonical(t.Client, spec.path, node)
			if err != nil {
				return strictWrongStateResource{}, err
			}
		}
		result.properties[key] = property
	}
	if spec.body {
		response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: spec.path, NoRedirect: true})
		if err != nil {
			return strictWrongStateResource{}, err
		}
		strictNoteStatus(t, label+" GET", response)
		result.bodyStatus = response.Status
		result.body = append([]byte(nil), response.Body...)
	}
	if spec.members {
		members, err := strictACEvaluationMembers(ctx, t, spec.path, label+" members")
		if strictACEvaluationIsSkip(err) {
			return strictWrongStateResource{}, fmt.Errorf("%s", err)
		}
		if err != nil {
			return strictWrongStateResource{}, err
		}
		result.members = members
	}
	return result, nil
}

func strictWrongStateDirectPrecondition(node *strictXMLNode, expected string) error {
	matches := 0
	for _, child := range node.Children {
		if child.Name.Space == davNamespace && child.Name.Local == expected {
			matches++
		}
	}
	if matches != 1 {
		return fmt.Errorf("DAV:%s appears %d times as a direct child, want exactly one", expected, matches)
	}
	return nil
}

func strictWrongStateTopLevelError(response *client.Response, expected string) error {
	if response.Status != http.StatusForbidden && response.Status != http.StatusConflict {
		return fmt.Errorf("returned HTTP %d, want 403/409", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed DAV:error XML: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		return fmt.Errorf("response root is not DAV:error")
	}
	return strictWrongStateDirectPrecondition(root, expected)
}

func strictWrongStatePropfindError(response *client.Response, path, property, expected string, cl *client.Client) error {
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict {
		return strictWrongStateTopLevelError(response, expected)
	}
	if response.Status != http.StatusMultiStatus {
		return fmt.Errorf("returned HTTP %d, want 207 or 403/409", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("malformed PROPPATCH multistatus: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return fmt.Errorf("PROPPATCH response root is not DAV:multistatus")
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		return fmt.Errorf("PROPPATCH returned %d responses, want one", len(responses))
	}
	href := strictXMLText(strictXMLFirst(responses[0], davNamespace, "href"))
	resolved, err := strictPrincipalSearchResolveResponse(cl, response, href)
	if err != nil {
		return err
	}
	if strictPrincipalMatchPath(resolved) != strictPrincipalMatchPath(path) {
		return fmt.Errorf("PROPPATCH response href = %s, want %s", resolved, path)
	}
	propstats := strictXMLChildren(responses[0], davNamespace, "propstat")
	if len(propstats) != 1 {
		return fmt.Errorf("PROPPATCH returned %d propstats, want one", len(propstats))
	}
	status, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstats[0], davNamespace, "status")))
	if err != nil {
		return err
	}
	if status != http.StatusForbidden && status != http.StatusConflict {
		return fmt.Errorf("PROPPATCH propstat status = %d, want 403/409", status)
	}
	prop := strictXMLFirst(propstats[0], davNamespace, "prop")
	space := davNamespace
	local := property
	if property == "color" {
		space = testNamespace
	}
	properties := strictXMLChildren(prop, space, local)
	if len(properties) != 1 || len(prop.Children) != 1 {
		return fmt.Errorf("PROPPATCH propstat does not contain exactly the requested property")
	}
	errorNode := strictXMLFirst(propstats[0], davNamespace, "error")
	if errorNode == nil {
		return fmt.Errorf("PROPPATCH propstat omitted DAV:error")
	}
	return strictWrongStateDirectPrecondition(errorNode, expected)
}

func strictWrongStatePatchPropstat(response *client.Response, path string, key strictWrongStatePropertyKey, cl *client.Client) (*strictXMLNode, int, error) {
	if response.Status != http.StatusMultiStatus {
		return nil, 0, fmt.Errorf("PROPPATCH setup returned HTTP %d, want 207", response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("malformed PROPPATCH setup multistatus: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, 0, fmt.Errorf("PROPPATCH setup root is not DAV:multistatus")
	}
	responses := strictXMLChildren(root, davNamespace, "response")
	if len(responses) != 1 {
		return nil, 0, fmt.Errorf("PROPPATCH setup returned %d responses, want one", len(responses))
	}
	href := strictXMLText(strictXMLFirst(responses[0], davNamespace, "href"))
	resolved, err := strictPrincipalSearchResolveResponse(cl, response, href)
	if err != nil {
		return nil, 0, err
	}
	if strictPrincipalMatchPath(resolved) != strictPrincipalMatchPath(path) {
		return nil, 0, fmt.Errorf("PROPPATCH setup href = %s, want %s", resolved, path)
	}
	propstats := strictXMLChildren(responses[0], davNamespace, "propstat")
	if len(propstats) != 1 {
		return nil, 0, fmt.Errorf("PROPPATCH setup returned %d propstats, want one", len(propstats))
	}
	status, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstats[0], davNamespace, "status")))
	if err != nil {
		return nil, 0, err
	}
	prop := strictXMLFirst(propstats[0], davNamespace, "prop")
	if prop == nil || len(prop.Children) != 1 || len(strictXMLChildren(prop, key.space, key.local)) != 1 {
		return nil, 0, fmt.Errorf("PROPPATCH setup does not contain exactly the requested property")
	}
	return propstats[0], status, nil
}

func strictWrongStatePatchSuccess(response *client.Response, path string, key strictWrongStatePropertyKey, cl *client.Client) error {
	_, status, err := strictWrongStatePatchPropstat(response, path, key, cl)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("PROPPATCH setup propstat status = %d, want 200", status)
	}
	return nil
}

func strictWrongStatePatchRefusal(response *client.Response, path string, key strictWrongStatePropertyKey, cl *client.Client) (bool, error) {
	if response.Status >= 400 && response.Status < 500 || response.Status == http.StatusNotImplemented {
		return true, nil
	}
	if response.Status != http.StatusMultiStatus {
		return false, nil
	}
	propstat, status, err := strictWrongStatePatchPropstat(response, path, key, cl)
	if err != nil {
		return false, err
	}
	if status == http.StatusOK {
		return false, nil
	}
	if status != http.StatusForbidden && status != http.StatusConflict {
		return false, fmt.Errorf("PROPPATCH setup propstat status = %d, want 200/403/409", status)
	}
	errorNode := strictXMLFirst(propstat, davNamespace, "error")
	if errorNode == nil || len(errorNode.Children) != 1 || errorNode.Children[0].Name.Space != davNamespace {
		return false, fmt.Errorf("PROPPATCH setup refusal does not contain one direct DAV precondition")
	}
	return true, nil
}

func strictWrongStateAutoVersion(ctx context.Context, t *harness.T, path, label string) (string, error) {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, "auto-version")
	if err != nil {
		return "", err
	}
	node, _, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "auto-version", http.StatusOK)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(node.Text) != "" || len(node.Children) > 1 {
		return "", fmt.Errorf("DAV:auto-version has an invalid shape")
	}
	if len(node.Children) == 0 {
		return "", nil
	}
	child := node.Children[0]
	if child.Name.Space != davNamespace || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
		return "", fmt.Errorf("DAV:auto-version has an invalid value")
	}
	switch child.Name.Local {
	case "checkout-checkin", "checkout-unlocked-checkin", "checkout", "locked-checkout":
		return child.Name.Local, nil
	default:
		return "", fmt.Errorf("DAV:auto-version contains unknown value %s", child.Name.Local)
	}
}

func strictWrongStateAutoAllowsUnlocked(value string) bool {
	switch value {
	case "checkout-checkin", "checkout-unlocked-checkin", "checkout":
		return true
	default:
		return false
	}
}
