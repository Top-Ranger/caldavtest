package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

func strictVersionGraphDoReport(ctx context.Context, t *harness.T, path string, body []byte, label string) (*client.Response, error) {
	response, err := t.Client.Do(ctx, client.Request{Method: "REPORT", Path: path, Body: body, Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}

func strictVersionGraphMultistatus(response *client.Response, label string) (*strictXMLNode, error) {
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("%s returned HTTP %d, want 207", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%s returned malformed XML: %v", label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("%s response root is not DAV:multistatus", label)
	}
	return root, nil
}

func strictVersionGraphResponsePath(cl *client.Client, response *strictXMLNode, basePath, label string) (string, error) {
	hrefs := strictXMLChildren(response, davNamespace, "href")
	if len(hrefs) != 1 || len(hrefs[0].Children) != 0 || strings.TrimSpace(hrefs[0].Text) == "" {
		return "", fmt.Errorf("%s response requires exactly one nonempty DAV:href", label)
	}
	path, err := strictVersionLifecyclePath(cl, basePath, hrefs[0].Text)
	if err != nil {
		return "", fmt.Errorf("%s response href: %v", label, err)
	}
	return path, nil
}

func strictVersionGraphResponseMap(cl *client.Client, root *strictXMLNode, basePath, label string) (map[string]*strictXMLNode, error) {
	responses := map[string]*strictXMLNode{}
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		path, err := strictVersionGraphResponsePath(cl, response, basePath, label)
		if err != nil {
			return nil, err
		}
		if responses[path] != nil {
			return nil, fmt.Errorf("%s returned duplicate response href %s", label, path)
		}
		responses[path] = response
	}
	return responses, nil
}

func strictVersionGraphExpectResponses(label string, responses map[string]*strictXMLNode, expected []string) error {
	actual := make([]string, 0, len(responses))
	for path := range responses {
		actual = append(actual, path)
	}
	sort.Strings(actual)
	canonical := append([]string{}, expected...)
	sort.Strings(canonical)
	if !reflect.DeepEqual(actual, canonical) {
		return fmt.Errorf("%s response membership = %v, want %v", label, actual, canonical)
	}
	return nil
}

func strictVersionGraphProperty(response *strictXMLNode, space, local, label string) (*strictXMLNode, error) {
	var found *strictXMLNode
	foundStatus := 0
	count := 0
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		statuses := strictXMLChildren(propstat, davNamespace, "status")
		props := strictXMLChildren(propstat, davNamespace, "prop")
		if len(statuses) != 1 || len(props) != 1 {
			return nil, fmt.Errorf("%s propstat requires one DAV:status and one DAV:prop", label)
		}
		status, err := dav.StatusCode(strictXMLText(statuses[0]))
		if err != nil {
			return nil, fmt.Errorf("%s propstat status: %v", label, err)
		}
		for _, property := range strictXMLChildren(props[0], space, local) {
			count++
			found = property
			foundStatus = status
		}
	}
	if count != 1 {
		return nil, fmt.Errorf("%s returned DAV:%s %d times, want exactly once", label, local, count)
	}
	if foundStatus != http.StatusOK {
		return nil, fmt.Errorf("%s DAV:%s propstat status = %d, want 200", label, local, foundStatus)
	}
	return found, nil
}

func strictVersionGraphVerifyName(response *strictXMLNode, expected, label string) error {
	property, err := strictVersionGraphProperty(response, davNamespace, "version-name", label)
	if err != nil {
		return err
	}
	if len(property.Children) != 0 || property.Text != expected {
		return fmt.Errorf("%s version-name = %q, want %q", label, property.Text, expected)
	}
	return nil
}

func strictVersionGraphVerifyHrefs(cl *client.Client, response *strictXMLNode, local, owner string, expected []string, label string) error {
	property, err := strictVersionGraphProperty(response, davNamespace, local, label)
	if err != nil {
		return err
	}
	if strings.TrimSpace(property.Text) != "" {
		return fmt.Errorf("%s DAV:%s contains character data", label, local)
	}
	values := []string{}
	seen := map[string]bool{}
	for _, child := range property.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || len(child.Children) != 0 || strings.TrimSpace(child.Text) == "" {
			return fmt.Errorf("%s DAV:%s requires only nonempty DAV:href children", label, local)
		}
		path, err := strictVersionLifecyclePath(cl, owner, child.Text)
		if err != nil {
			return fmt.Errorf("%s DAV:%s href: %v", label, local, err)
		}
		if seen[path] {
			return fmt.Errorf("%s DAV:%s contains duplicate href %s", label, local, path)
		}
		seen[path] = true
		values = append(values, path)
	}
	sort.Strings(values)
	canonical := append([]string{}, expected...)
	sort.Strings(canonical)
	if !reflect.DeepEqual(values, canonical) {
		return fmt.Errorf("%s DAV:%s hrefs = %v, want %v", label, local, values, canonical)
	}
	return nil
}

func strictVersionGraphExpandedResponses(cl *client.Client, response *strictXMLNode, local, owner string, expected []string, label string) (map[string]*strictXMLNode, error) {
	property, err := strictVersionGraphProperty(response, davNamespace, local, label)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(property.Text) != "" {
		return nil, fmt.Errorf("%s expanded DAV:%s contains character data", label, local)
	}
	responses := map[string]*strictXMLNode{}
	for _, child := range property.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "response" {
			return nil, fmt.Errorf("%s expanded DAV:%s contains unexpanded or unexpected child {%s}%s", label, local, child.Name.Space, child.Name.Local)
		}
		path, err := strictVersionGraphResponsePath(cl, child, owner, label+" DAV:"+local)
		if err != nil {
			return nil, err
		}
		if responses[path] != nil {
			return nil, fmt.Errorf("%s expanded DAV:%s contains duplicate response %s", label, local, path)
		}
		responses[path] = child
	}
	if err := strictVersionGraphExpectResponses(label+" DAV:"+local, responses, expected); err != nil {
		return nil, err
	}
	return responses, nil
}

func strictVersionGraphTreeBody() []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:version-tree xmlns:D="DAV:"><D:prop><D:version-name/><D:predecessor-set/><D:successor-set/><D:version-history/></D:prop></D:version-tree>`)
}

func strictVersionGraphVerifyTree(cl *client.Client, root *strictXMLNode, target string, snapshot *strictVersionGraphSnapshot, label string) error {
	responses, err := strictVersionGraphResponseMap(cl, root, target, label)
	if err != nil {
		return err
	}
	if err := strictVersionGraphExpectResponses(label, responses, snapshot.historyVersions); err != nil {
		return err
	}
	for path, response := range responses {
		version := snapshot.versions[path]
		itemLabel := label + " " + path
		if err := strictVersionGraphVerifyName(response, version.name, itemLabel); err != nil {
			return err
		}
		if err := strictVersionGraphVerifyHrefs(cl, response, "predecessor-set", path, version.predecessors, itemLabel); err != nil {
			return err
		}
		if err := strictVersionGraphVerifyHrefs(cl, response, "successor-set", path, version.successors, itemLabel); err != nil {
			return err
		}
		if err := strictVersionGraphVerifyHrefs(cl, response, "version-history", path, []string{version.history}, itemLabel); err != nil {
			return err
		}
	}
	return nil
}

func strictVersionGraphVersionProperties(includeHistory bool) string {
	var builder strings.Builder
	builder.WriteString(`<D:property name="version-name"/>`)
	builder.WriteString(`<D:property name="predecessor-set"><D:property name="version-name"/></D:property>`)
	builder.WriteString(`<D:property name="successor-set"><D:property name="version-name"/></D:property>`)
	if includeHistory {
		builder.WriteString(`<D:property name="version-history"><D:property name="version-set">`)
		builder.WriteString(strictVersionGraphVersionProperties(false))
		builder.WriteString(`</D:property></D:property>`)
	}
	return builder.String()
}

func strictVersionGraphControlledExpandBody() []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:expand-property xmlns:D="DAV:"><D:property name="checked-in">` + strictVersionGraphVersionProperties(true) + `</D:property></D:expand-property>`)
}

func strictVersionGraphHistoryExpandBody() []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:expand-property xmlns:D="DAV:"><D:property name="version-set">` + strictVersionGraphVersionProperties(false) + `</D:property></D:expand-property>`)
}

func strictVersionGraphVerifyExpandedName(cl *client.Client, response *strictXMLNode, path string, snapshot *strictVersionGraphSnapshot, label string) error {
	version, ok := snapshot.versions[path]
	if !ok {
		return fmt.Errorf("%s expanded response %s is not a member of the direct history baseline", label, path)
	}
	return strictVersionGraphVerifyName(response, version.name, label+" "+path)
}

func strictVersionGraphVerifyExpandedVersion(cl *client.Client, response *strictXMLNode, path string, snapshot *strictVersionGraphSnapshot, label string, includeHistory bool) error {
	version, ok := snapshot.versions[path]
	if !ok {
		return fmt.Errorf("%s expanded response %s is not a member of the direct history baseline", label, path)
	}
	itemLabel := label + " " + path
	if err := strictVersionGraphVerifyName(response, version.name, itemLabel); err != nil {
		return err
	}
	for _, local := range []string{"predecessor-set", "successor-set"} {
		expected := version.predecessors
		if local == "successor-set" {
			expected = version.successors
		}
		linked, err := strictVersionGraphExpandedResponses(cl, response, local, path, expected, itemLabel)
		if err != nil {
			return err
		}
		for linkedPath, linkedResponse := range linked {
			if err := strictVersionGraphVerifyExpandedName(cl, linkedResponse, linkedPath, snapshot, itemLabel+" "+local); err != nil {
				return err
			}
		}
	}
	if includeHistory {
		histories, err := strictVersionGraphExpandedResponses(cl, response, "version-history", path, []string{version.history}, itemLabel)
		if err != nil {
			return err
		}
		for historyPath, historyResponse := range histories {
			if err := strictVersionGraphVerifyExpandedHistory(cl, historyResponse, historyPath, snapshot, itemLabel+" version-history"); err != nil {
				return err
			}
		}
	}
	return nil
}

func strictVersionGraphVerifyExpandedHistory(cl *client.Client, response *strictXMLNode, historyPath string, snapshot *strictVersionGraphSnapshot, label string) error {
	if historyPath != snapshot.controlledHistory {
		return fmt.Errorf("%s expanded history = %s, want %s", label, historyPath, snapshot.controlledHistory)
	}
	versions, err := strictVersionGraphExpandedResponses(cl, response, "version-set", historyPath, snapshot.historyVersions, label)
	if err != nil {
		return err
	}
	for path, versionResponse := range versions {
		if err := strictVersionGraphVerifyExpandedVersion(cl, versionResponse, path, snapshot, label+" version-set", false); err != nil {
			return err
		}
	}
	return nil
}

func strictVersionGraphVerifyControlledExpansion(cl *client.Client, root *strictXMLNode, state *strictVersionGraphState, snapshot *strictVersionGraphSnapshot, label string) error {
	responses, err := strictVersionGraphResponseMap(cl, root, state.target, label)
	if err != nil {
		return err
	}
	if err := strictVersionGraphExpectResponses(label, responses, []string{state.target}); err != nil {
		return err
	}
	current, err := strictVersionGraphExpandedResponses(cl, responses[state.target], "checked-in", state.target, []string{snapshot.controlledCurrent}, label)
	if err != nil {
		return err
	}
	for path, response := range current {
		if err := strictVersionGraphVerifyExpandedVersion(cl, response, path, snapshot, label+" checked-in", true); err != nil {
			return err
		}
	}
	return nil
}

func strictVersionGraphVerifyHistoryExpansion(cl *client.Client, root *strictXMLNode, state *strictVersionGraphState, snapshot *strictVersionGraphSnapshot, label string) error {
	responses, err := strictVersionGraphResponseMap(cl, root, state.history, label)
	if err != nil {
		return err
	}
	if err := strictVersionGraphExpectResponses(label, responses, []string{state.history}); err != nil {
		return err
	}
	return strictVersionGraphVerifyExpandedHistory(cl, responses[state.history], state.history, snapshot, label)
}

func strictVersionGraphRunTree(ctx context.Context, t *harness.T, state *strictVersionGraphState, expectation *strictVersionGraphExpectation, snapshot *strictVersionGraphSnapshot, target, label string) error {
	state.started = true
	response, err := strictVersionGraphDoReport(ctx, t, target, strictVersionGraphTreeBody(), label)
	if err != nil {
		return err
	}
	root, err := strictVersionGraphMultistatus(response, label)
	if err != nil {
		return err
	}
	if err := strictVersionGraphVerifyTree(t.Client, root, target, snapshot, label); err != nil {
		return err
	}
	if err := strictVersionGraphVerifyUnchanged(ctx, t, state, expectation, snapshot, label); err != nil {
		return err
	}
	state.completed++
	return nil
}

func strictVersionGraphRunExpansion(ctx context.Context, t *harness.T, state *strictVersionGraphState, expectation *strictVersionGraphExpectation, snapshot *strictVersionGraphSnapshot, target, label string, controlled bool) error {
	state.started = true
	body := strictVersionGraphHistoryExpandBody()
	if controlled {
		body = strictVersionGraphControlledExpandBody()
	}
	response, err := strictVersionGraphDoReport(ctx, t, target, body, label)
	if err != nil {
		return err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		if err := strictVersionGraphVerifyUnchanged(ctx, t, state, expectation, snapshot, label+" refused expansion"); err != nil {
			return err
		}
		t.Notef("%s reduced coverage: optional DAV:expand-property returned HTTP %d with no state change", label, response.Status)
		return nil
	}
	root, err := strictVersionGraphMultistatus(response, label)
	if err != nil {
		return err
	}
	if controlled {
		err = strictVersionGraphVerifyControlledExpansion(t.Client, root, state, snapshot, label)
	} else {
		err = strictVersionGraphVerifyHistoryExpansion(t.Client, root, state, snapshot, label)
	}
	if err != nil {
		return err
	}
	if err := strictVersionGraphVerifyUnchanged(ctx, t, state, expectation, snapshot, label); err != nil {
		return err
	}
	state.completed++
	return nil
}

func strictVersionGraphRunTopology(ctx context.Context, t *harness.T, state *strictVersionGraphState, branched bool) error {
	label := "simple history"
	if branched {
		label = "branching history"
	}
	expectation := strictVersionGraphNewExpectation(state, label, false, []string{})
	snapshot, err := strictVersionGraphCapture(ctx, t, state, expectation)
	if err != nil {
		return err
	}
	if err := strictVersionGraphRunTree(ctx, t, state, expectation, snapshot, state.target, "19c.12 "+label+" controlled version-tree"); err != nil {
		return err
	}
	if err := strictVersionGraphRunTree(ctx, t, state, expectation, snapshot, expectation.root, "19c.12 "+label+" version version-tree"); err != nil {
		return err
	}
	if err := strictVersionGraphRunExpansion(ctx, t, state, expectation, snapshot, state.target, "19c.12 "+label+" controlled expand-property", true); err != nil {
		return err
	}
	if err := strictVersionGraphRunExpansion(ctx, t, state, expectation, snapshot, state.history, "19c.12 "+label+" history expand-property", false); err != nil {
		return err
	}
	return nil
}
