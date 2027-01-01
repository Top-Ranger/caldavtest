package groups

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictPrincipalSearchMatrixCaseID = "19c.3-principal-property-search-matrix"

type strictPrincipalSearchMatrixInconclusive struct {
	reason string
}

func (e *strictPrincipalSearchMatrixInconclusive) Error() string { return e.reason }

func strictPrincipalSearchMatrixSkipf(format string, args ...any) error {
	return &strictPrincipalSearchMatrixInconclusive{reason: fmt.Sprintf(format, args...)}
}

func strictPrincipalSearchMatrixIsSkip(err error) bool {
	var target *strictPrincipalSearchMatrixInconclusive
	return errors.As(err, &target)
}

type strictPrincipalSearchMatrixXMLContent struct {
	text  string
	child *strictPrincipalSearchMatrixXMLNode
}

type strictPrincipalSearchMatrixXMLNode struct {
	name    xml.Name
	attr    []xml.Attr
	content []strictPrincipalSearchMatrixXMLContent
}

func strictPrincipalSearchMatrixParseXML(body []byte) (*strictPrincipalSearchMatrixXMLNode, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	var root *strictPrincipalSearchMatrixXMLNode
	var stack []*strictPrincipalSearchMatrixXMLNode
	appendText := func(node *strictPrincipalSearchMatrixXMLNode, text string) {
		if len(node.content) != 0 && node.content[len(node.content)-1].child == nil {
			node.content[len(node.content)-1].text += text
			return
		}
		node.content = append(node.content, strictPrincipalSearchMatrixXMLContent{text: text})
	}
	for {
		token, err := decoder.Token()
		if err != nil {
			if err == io.EOF {
				if len(stack) != 0 {
					return nil, fmt.Errorf("unexpected XML EOF")
				}
				if root == nil {
					return nil, fmt.Errorf("empty XML document")
				}
				return root, nil
			}
			return nil, err
		}
		switch value := token.(type) {
		case xml.StartElement:
			node := &strictPrincipalSearchMatrixXMLNode{name: value.Name, attr: append([]xml.Attr(nil), value.Attr...)}
			if len(stack) == 0 {
				if root != nil {
					return nil, fmt.Errorf("multiple XML root elements")
				}
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.content = append(parent.content, strictPrincipalSearchMatrixXMLContent{child: node})
			}
			stack = append(stack, node)
		case xml.CharData:
			if len(stack) == 0 {
				if strings.TrimSpace(string(value)) != "" {
					return nil, fmt.Errorf("character data outside the XML root")
				}
			} else {
				appendText(stack[len(stack)-1], string(value))
			}
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, fmt.Errorf("unexpected XML end element")
			}
			stack = stack[:len(stack)-1]
		}
	}
}

func strictPrincipalSearchMatrixChildren(node *strictPrincipalSearchMatrixXMLNode, space, local string) []*strictPrincipalSearchMatrixXMLNode {
	if node == nil {
		return nil
	}
	var children []*strictPrincipalSearchMatrixXMLNode
	for _, content := range node.content {
		if content.child != nil && content.child.name.Space == space && content.child.name.Local == local {
			children = append(children, content.child)
		}
	}
	return children
}

func strictPrincipalSearchMatrixFirst(node *strictPrincipalSearchMatrixXMLNode, space, local string) *strictPrincipalSearchMatrixXMLNode {
	children := strictPrincipalSearchMatrixChildren(node, space, local)
	if len(children) == 0 {
		return nil
	}
	return children[0]
}

func strictPrincipalSearchMatrixText(node *strictPrincipalSearchMatrixXMLNode) string {
	if node == nil {
		return ""
	}
	var text strings.Builder
	for _, content := range node.content {
		if content.child == nil {
			text.WriteString(content.text)
		} else {
			text.WriteString(strictPrincipalSearchMatrixText(content.child))
		}
	}
	return strings.TrimSpace(text.String())
}

func strictPrincipalSearchMatrixSegments(node *strictPrincipalSearchMatrixXMLNode) []string {
	var segments []string
	var walk func(*strictPrincipalSearchMatrixXMLNode)
	walk = func(current *strictPrincipalSearchMatrixXMLNode) {
		if current == nil {
			return
		}
		var text strings.Builder
		flush := func() {
			if text.Len() != 0 {
				segments = append(segments, text.String())
				text.Reset()
			}
		}
		for _, content := range current.content {
			if content.child == nil {
				text.WriteString(content.text)
				continue
			}
			flush()
			walk(content.child)
		}
		flush()
	}
	walk(node)
	return segments
}

func strictPrincipalSearchMatrixAttributes(node *strictPrincipalSearchMatrixXMLNode) map[string]string {
	attributes := map[string]string{}
	if node == nil {
		return attributes
	}
	for _, attribute := range node.attr {
		if attribute.Name.Space == "xmlns" || attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
			continue
		}
		attributes[attribute.Name.Space+"\x00"+attribute.Name.Local] = attribute.Value
	}
	return attributes
}

func strictPrincipalSearchMatrixNodesEqual(a, b *strictPrincipalSearchMatrixXMLNode) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.name != b.name || len(a.content) != len(b.content) {
		return false
	}
	aAttributes := strictPrincipalSearchMatrixAttributes(a)
	bAttributes := strictPrincipalSearchMatrixAttributes(b)
	if len(aAttributes) != len(bAttributes) {
		return false
	}
	for name, value := range aAttributes {
		if bAttributes[name] != value {
			return false
		}
	}
	for index := range a.content {
		aContent := a.content[index]
		bContent := b.content[index]
		if (aContent.child == nil) != (bContent.child == nil) {
			return false
		}
		if aContent.child == nil {
			if aContent.text != bContent.text {
				return false
			}
		} else if !strictPrincipalSearchMatrixNodesEqual(aContent.child, bContent.child) {
			return false
		}
	}
	return true
}

func strictPrincipalSearchMatrixSegmentsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

type strictPrincipalSearchMatrixValue struct {
	status   int
	present  bool
	node     *strictPrincipalSearchMatrixXMLNode
	segments []string
}

func strictPrincipalSearchMatrixNewValue(status int, node *strictPrincipalSearchMatrixXMLNode) strictPrincipalSearchMatrixValue {
	return strictPrincipalSearchMatrixValue{status: status, present: status == http.StatusOK, node: node, segments: strictPrincipalSearchMatrixSegments(node)}
}

func strictPrincipalSearchMatrixValuesEqual(a, b strictPrincipalSearchMatrixValue) bool {
	return a.status == b.status && a.present == b.present && strictPrincipalSearchMatrixNodesEqual(a.node, b.node) && strictPrincipalSearchMatrixSegmentsEqual(a.segments, b.segments)
}

type strictPrincipalSearchMatrixResponse struct {
	path string
	key  string
	node *strictPrincipalSearchMatrixXMLNode
}

type strictPrincipalSearchMatrixResource struct {
	path       string
	key        string
	principal  bool
	collection bool
	depth      int
	properties map[string]strictPrincipalSearchMatrixValue
}

type strictPrincipalSearchMatrixCollection struct {
	path       string
	key        string
	properties []strictPrincipalSearchProperty
}

type strictPrincipalSearchMatrixSnapshotCollection struct {
	resources map[string]strictPrincipalSearchMatrixResource
}

type strictPrincipalSearchMatrixSnapshot struct {
	collections map[string]strictPrincipalSearchMatrixSnapshotCollection
}

type strictPrincipalSearchMatrixState struct {
	run         *strictPrincipalSearchRun
	principal   string
	own         string
	collections []*strictPrincipalSearchMatrixCollection
	properties  []strictPrincipalSearchProperty
	fixtures    []*strictPrincipalSearchFixture
	baseline    strictPrincipalSearchMatrixSnapshot
	baselineSet bool
}

type strictPrincipalSearchMatrixApplyCandidate struct {
	resource    string
	collections []*strictPrincipalSearchMatrixCollection
}

func strictPrincipalSearchMatrixPropertyKey(property strictPrincipalSearchProperty) string {
	return strictPrincipalSearchPropertyKey(property)
}

func strictPrincipalSearchMatrixHasProperty(collection *strictPrincipalSearchMatrixCollection, property strictPrincipalSearchProperty) bool {
	key := strictPrincipalSearchMatrixPropertyKey(property)
	for _, candidate := range collection.properties {
		if strictPrincipalSearchMatrixPropertyKey(candidate) == key {
			return true
		}
	}
	return false
}

func strictPrincipalSearchMatrixParseMultistatus(cl *client.Client, response *client.Response) (map[string]strictPrincipalSearchMatrixResponse, error) {
	root, err := strictPrincipalSearchMatrixParseXML(response.Body)
	if err != nil {
		return nil, err
	}
	if root == nil || root.name.Space != davNamespace || root.name.Local != "multistatus" {
		return nil, fmt.Errorf("response root is not DAV:multistatus")
	}
	responses := map[string]strictPrincipalSearchMatrixResponse{}
	for _, node := range strictPrincipalSearchMatrixChildren(root, davNamespace, "response") {
		href := strictPrincipalSearchMatrixText(strictPrincipalSearchMatrixFirst(node, davNamespace, "href"))
		if href == "" {
			return nil, fmt.Errorf("response omitted DAV:href")
		}
		resolved, err := strictPrincipalSearchResolveResponse(cl, response, href)
		if err != nil {
			return nil, err
		}
		key := strictHrefPath(resolved)
		if _, exists := responses[key]; exists {
			return nil, fmt.Errorf("duplicate response href %s", href)
		}
		responses[key] = strictPrincipalSearchMatrixResponse{path: resolved, key: key, node: node}
	}
	return responses, nil
}

func strictPrincipalSearchMatrixProperty(response strictPrincipalSearchMatrixResponse, property strictPrincipalSearchProperty) (int, *strictPrincipalSearchMatrixXMLNode, error) {
	code := 0
	matches := 0
	var value *strictPrincipalSearchMatrixXMLNode
	for _, propstat := range strictPrincipalSearchMatrixChildren(response.node, davNamespace, "propstat") {
		prop := strictPrincipalSearchMatrixFirst(propstat, davNamespace, "prop")
		if prop == nil {
			return 0, nil, fmt.Errorf("propstat omitted DAV:prop")
		}
		for _, content := range prop.content {
			child := content.child
			if child == nil || child.name.Space != property.space || child.name.Local != property.local {
				continue
			}
			matches++
			value = child
			status := strictPrincipalSearchMatrixText(strictPrincipalSearchMatrixFirst(propstat, davNamespace, "status"))
			parsed, err := dav.StatusCode(status)
			if err != nil {
				return 0, nil, err
			}
			code = parsed
		}
	}
	if matches != 1 {
		return 0, nil, fmt.Errorf("property {%s}%s propstat count = %d, want 1", property.space, property.local, matches)
	}
	return code, value, nil
}

func strictPrincipalSearchMatrixPropfind(ctx context.Context, t *harness.T, cl *client.Client, path, depth string, properties []strictPrincipalSearchProperty, label string) (map[string]strictPrincipalSearchMatrixResponse, error) {
	bodyProperties := make([]string, 0, len(properties))
	for _, property := range properties {
		bodyProperties = append(bodyProperties, strictPrincipalSearchEmptyProperty(property))
	}
	response, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, bodyProperties...),
		Headers: map[string]string{"Depth": depth, "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true,
	})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return nil, strictPrincipalSearchMatrixSkipf("%s returned HTTP %d, want 207", label, response.Status)
	}
	responses, err := strictPrincipalSearchMatrixParseMultistatus(cl, response)
	if err != nil {
		return nil, err
	}
	return responses, nil
}

func strictPrincipalSearchMatrixReadProperty(ctx context.Context, t *harness.T, cl *client.Client, path string, property strictPrincipalSearchProperty, label string) (strictPrincipalSearchMatrixValue, error) {
	responses, err := strictPrincipalSearchMatrixPropfind(ctx, t, cl, path, "0", []strictPrincipalSearchProperty{property}, label)
	if err != nil {
		return strictPrincipalSearchMatrixValue{}, err
	}
	key := strictHrefPath(path)
	response, ok := responses[key]
	if !ok || len(responses) != 1 {
		return strictPrincipalSearchMatrixValue{}, strictPrincipalSearchMatrixSkipf("%s returned %d responses and target presence %v, want only %s", label, len(responses), ok, key)
	}
	code, node, err := strictPrincipalSearchMatrixProperty(response, property)
	if err != nil {
		return strictPrincipalSearchMatrixValue{}, err
	}
	if code != http.StatusOK && code != http.StatusNotFound && code != http.StatusForbidden {
		return strictPrincipalSearchMatrixValue{}, strictPrincipalSearchMatrixSkipf("%s property {%s}%s returned propstat %d", label, property.space, property.local, code)
	}
	return strictPrincipalSearchMatrixNewValue(code, node), nil
}

func strictPrincipalSearchMatrixEnumerate(ctx context.Context, t *harness.T, cl *client.Client, collection *strictPrincipalSearchMatrixCollection, properties []strictPrincipalSearchProperty, label string) (map[string]strictPrincipalSearchMatrixResource, error) {
	resourceType := strictPrincipalSearchProperty{space: davNamespace, local: "resourcetype", prefix: "D"}
	propfindProperties := append([]strictPrincipalSearchProperty{resourceType}, properties...)
	resources := map[string]strictPrincipalSearchMatrixResource{}
	type queueItem struct {
		path  string
		depth int
	}
	queue := []queueItem{{path: collection.path}}
	visited := map[string]bool{}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		key := strictHrefPath(item.path)
		if visited[key] {
			continue
		}
		visited[key] = true
		responses, err := strictPrincipalSearchMatrixPropfind(ctx, t, cl, item.path, "1", propfindProperties, label+" "+key)
		if err != nil {
			return nil, err
		}
		target, ok := responses[key]
		if !ok {
			return nil, strictPrincipalSearchMatrixSkipf("enumeration %s omitted its target response", key)
		}
		code, node, err := strictPrincipalSearchMatrixProperty(target, resourceType)
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK || strictPrincipalSearchMatrixFirst(node, davNamespace, "collection") == nil {
			return nil, strictPrincipalSearchMatrixSkipf("enumeration target %s is not a readable DAV collection", key)
		}
		resources[key] = strictPrincipalSearchMatrixResource{path: target.path, key: key, collection: true, depth: item.depth, properties: map[string]strictPrincipalSearchMatrixValue{}}
		keys := make([]string, 0, len(responses))
		for memberKey := range responses {
			keys = append(keys, memberKey)
		}
		sort.Strings(keys)
		for _, memberKey := range keys {
			if memberKey == key {
				continue
			}
			member := responses[memberKey]
			code, node, err := strictPrincipalSearchMatrixProperty(member, resourceType)
			if err != nil {
				return nil, err
			}
			if code != http.StatusOK {
				return nil, strictPrincipalSearchMatrixSkipf("enumeration member %s returned resourcetype propstat %d", memberKey, code)
			}
			resource := strictPrincipalSearchMatrixResource{
				path: member.path, key: memberKey, depth: item.depth + 1, properties: map[string]strictPrincipalSearchMatrixValue{},
				principal:  strictPrincipalSearchMatrixFirst(node, davNamespace, "principal") != nil,
				collection: strictPrincipalSearchMatrixFirst(node, davNamespace, "collection") != nil,
			}
			if resource.principal {
				for _, property := range properties {
					propertyCode, propertyNode, err := strictPrincipalSearchMatrixProperty(member, property)
					if err != nil {
						return nil, err
					}
					if propertyCode != http.StatusOK && propertyCode != http.StatusNotFound && propertyCode != http.StatusForbidden {
						return nil, strictPrincipalSearchMatrixSkipf("enumeration member %s property {%s}%s returned propstat %d", memberKey, property.space, property.local, propertyCode)
					}
					resource.properties[strictPrincipalSearchMatrixPropertyKey(property)] = strictPrincipalSearchMatrixNewValue(propertyCode, propertyNode)
				}
			}
			if existing, exists := resources[memberKey]; exists && existing.depth <= resource.depth {
				continue
			}
			resources[memberKey] = resource
			if resource.collection {
				queue = append(queue, queueItem{path: resource.path, depth: resource.depth})
			}
		}
		if len(resources) > 64 {
			return nil, strictPrincipalSearchMatrixSkipf("principal collection %s exceeds 64 discovered resources", collection.key)
		}
	}
	return resources, nil
}

func strictPrincipalSearchMatrixCapture(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, label string) (strictPrincipalSearchMatrixSnapshot, error) {
	snapshot := strictPrincipalSearchMatrixSnapshot{collections: map[string]strictPrincipalSearchMatrixSnapshotCollection{}}
	for _, collection := range state.collections {
		resources, err := strictPrincipalSearchMatrixEnumerate(ctx, t, t.Client, collection, state.properties, label+" "+collection.key)
		if err != nil {
			return snapshot, err
		}
		snapshot.collections[collection.key] = strictPrincipalSearchMatrixSnapshotCollection{resources: resources}
	}
	return snapshot, nil
}

func strictPrincipalSearchMatrixSnapshotsEqual(a, b strictPrincipalSearchMatrixSnapshot) bool {
	if len(a.collections) != len(b.collections) {
		return false
	}
	for key, aCollection := range a.collections {
		bCollection, ok := b.collections[key]
		if !ok || len(aCollection.resources) != len(bCollection.resources) {
			return false
		}
		for resourceKey, aResource := range aCollection.resources {
			bResource, ok := bCollection.resources[resourceKey]
			if !ok || aResource.path != bResource.path || aResource.principal != bResource.principal || aResource.collection != bResource.collection || aResource.depth != bResource.depth || len(aResource.properties) != len(bResource.properties) {
				return false
			}
			for propertyKey, aValue := range aResource.properties {
				bValue, ok := bResource.properties[propertyKey]
				if !ok || !strictPrincipalSearchMatrixValuesEqual(aValue, bValue) {
					return false
				}
			}
		}
	}
	return true
}

func strictPrincipalSearchMatrixRunProfile(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, label string, profile func(strictPrincipalSearchMatrixSnapshot) error) (result error) {
	before, err := strictPrincipalSearchMatrixCapture(ctx, t, state, label+" before")
	if err != nil {
		return err
	}
	defer func() {
		after, captureErr := strictPrincipalSearchMatrixCapture(ctx, t, state, label+" after")
		if captureErr != nil {
			if result == nil || strictPrincipalSearchMatrixIsSkip(result) {
				result = fmt.Errorf("%s post-profile baseline capture failed: %v", label, captureErr)
			} else {
				t.Notef("%s post-profile baseline capture failed: %v", label, captureErr)
			}
			return
		}
		if strictPrincipalSearchMatrixSnapshotsEqual(before, after) {
			return
		}
		t.Errorf("%s changed discovered membership, resources, or property baselines", label)
		if result == nil {
			result = fmt.Errorf("profile changed read-only baselines")
		}
	}()
	return profile(before)
}

func strictPrincipalSearchMatrixPotentialMatch(resource strictPrincipalSearchMatrixResource, collection *strictPrincipalSearchMatrixCollection, criteria []strictPrincipalSearchCriterion) (bool, error) {
	for _, criterion := range criteria {
		for _, property := range criterion.properties {
			if !strictPrincipalSearchMatrixHasProperty(collection, property) {
				return false, nil
			}
			value, ok := resource.properties[strictPrincipalSearchMatrixPropertyKey(property)]
			if !ok {
				return false, strictPrincipalSearchMatrixSkipf("member %s lacks a captured value for {%s}%s", resource.key, property.space, property.local)
			}
			if value.status == http.StatusForbidden {
				return false, strictPrincipalSearchMatrixSkipf("member %s property {%s}%s is inaccessible", resource.key, property.space, property.local)
			}
			if !value.present {
				return false, nil
			}
			matched := false
			for _, segment := range value.segments {
				if strings.Contains(strings.ToLower(segment), strings.ToLower(criterion.match)) {
					matched = true
					break
				}
			}
			if !matched {
				return false, nil
			}
		}
	}
	return true, nil
}

func strictPrincipalSearchMatrixExpected(snapshot strictPrincipalSearchMatrixSnapshot, collection *strictPrincipalSearchMatrixCollection, criteria []strictPrincipalSearchCriterion, own string) (map[string]bool, error) {
	expected := map[string]bool{}
	resources := snapshot.collections[collection.key].resources
	keys := make([]string, 0, len(resources))
	for key := range resources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		resource := resources[key]
		if key == collection.key || !resource.principal {
			continue
		}
		matched, err := strictPrincipalSearchMatrixPotentialMatch(resource, collection, criteria)
		if err != nil {
			return nil, err
		}
		if !matched {
			continue
		}
		if key != own {
			return nil, strictPrincipalSearchMatrixSkipf("fixture match %q is not unique to the current principal; member %s also satisfies the broadest substring/case-folded interpretation", criteria[0].match, key)
		}
		expected[key] = true
	}
	return expected, nil
}

func strictPrincipalSearchMatrixHrefSetsEqual(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if !b[key] {
			return false
		}
	}
	return true
}

func strictPrincipalSearchMatrixCheckHrefs(t *harness.T, result map[string]strictPrincipalSearchMatrixResponse, expected map[string]bool, label string) error {
	actual := map[string]bool{}
	for key := range result {
		actual[key] = true
	}
	if strictPrincipalSearchMatrixHrefSetsEqual(actual, expected) {
		return nil
	}
	missing := []string{}
	unexpected := []string{}
	for key := range expected {
		if !actual[key] {
			missing = append(missing, key)
		}
	}
	for key := range actual {
		if !expected[key] {
			unexpected = append(unexpected, key)
		}
	}
	sort.Strings(missing)
	sort.Strings(unexpected)
	t.Errorf("%s response href set differs: missing %v unexpected %v", label, missing, unexpected)
	return fmt.Errorf("response href set differs")
}

func strictPrincipalSearchMatrixReport(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, resource string, criteria []strictPrincipalSearchCriterion, returnProperties []strictPrincipalSearchProperty, applyTo bool, expected map[string]bool, label string) error {
	baselines := map[string]map[string]strictPrincipalSearchMatrixValue{}
	for href := range expected {
		baselines[href] = map[string]strictPrincipalSearchMatrixValue{}
		for _, property := range returnProperties {
			value, err := strictPrincipalSearchMatrixReadProperty(ctx, t, t.Client, href, property, label+" return baseline "+href+" "+property.local)
			if err != nil {
				return err
			}
			baselines[href][strictPrincipalSearchMatrixPropertyKey(property)] = value
		}
	}
	path, err := strictPrincipalSearchResolve(t.Client, resource)
	if err != nil {
		return err
	}
	response, err := t.Client.Do(ctx, client.Request{
		Method: "REPORT", Path: path, Body: strictPrincipalSearchBody(criteria, returnProperties, applyTo),
		Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true,
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207", label, response.Status)
		return fmt.Errorf("principal property search returned HTTP %d", response.Status)
	}
	responses, err := strictPrincipalSearchMatrixParseMultistatus(t.Client, response)
	if err != nil {
		t.Errorf("%s: %v", label, err)
		return err
	}
	if err := strictPrincipalSearchMatrixCheckHrefs(t, responses, expected, label); err != nil {
		return err
	}
	for href, baselineProperties := range baselines {
		responseNode := responses[href]
		for _, property := range returnProperties {
			code, node, err := strictPrincipalSearchMatrixProperty(responseNode, property)
			if err != nil {
				t.Errorf("%s response %s requested {%s}%s: %v", label, href, property.space, property.local, err)
				return err
			}
			baseline := baselineProperties[strictPrincipalSearchMatrixPropertyKey(property)]
			returned := strictPrincipalSearchMatrixNewValue(code, node)
			if baseline.present {
				if code != http.StatusOK || !strictPrincipalSearchMatrixValuesEqual(baseline, returned) {
					t.Errorf("%s response %s requested {%s}%s differs from its PROPFIND baseline", label, href, property.space, property.local)
					return fmt.Errorf("requested return property differs")
				}
				continue
			}
			if code != http.StatusForbidden && code != http.StatusNotFound {
				t.Errorf("%s response %s inaccessible {%s}%s returned propstat %d, want 403 or 404", label, href, property.space, property.local, code)
				return fmt.Errorf("inaccessible return property has wrong propstat")
			}
			t.Notef("%s response %s inaccessible {%s}%s was reported with propstat %d", label, href, property.space, property.local, code)
		}
	}
	return nil
}

func strictPrincipalSearchMatrixCollectionsWithOwn(snapshot strictPrincipalSearchMatrixSnapshot, state *strictPrincipalSearchMatrixState, criteria []strictPrincipalSearchCriterion) ([]*strictPrincipalSearchMatrixCollection, error) {
	var collections []*strictPrincipalSearchMatrixCollection
	for _, collection := range state.collections {
		resource, ok := snapshot.collections[collection.key].resources[state.own]
		if !ok || !resource.principal {
			continue
		}
		matched, err := strictPrincipalSearchMatrixPotentialMatch(resource, collection, criteria)
		if err != nil {
			return nil, err
		}
		if matched {
			collections = append(collections, collection)
		}
	}
	if len(collections) == 0 {
		return nil, strictPrincipalSearchMatrixSkipf("no discovered collection contains the current principal with values satisfying %q", criteria[0].match)
	}
	return collections, nil
}

func strictPrincipalSearchMatrixRunDirect(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, snapshot strictPrincipalSearchMatrixSnapshot, collections []*strictPrincipalSearchMatrixCollection, criteria []strictPrincipalSearchCriterion, returnProperties []strictPrincipalSearchProperty, positive bool, label string) error {
	positiveFound := false
	for _, collection := range collections {
		expected, err := strictPrincipalSearchMatrixExpected(snapshot, collection, criteria, state.own)
		if err != nil {
			return err
		}
		if positive && !expected[state.own] {
			continue
		}
		if !positive && len(expected) != 0 {
			return strictPrincipalSearchMatrixSkipf("negative fixture %q unexpectedly satisfies the broadest matching interpretation in %s", criteria[0].match, collection.key)
		}
		if err := strictPrincipalSearchMatrixReport(ctx, t, state, collection.path, criteria, returnProperties, false, expected, label+" "+collection.key); err != nil {
			return err
		}
		if expected[state.own] {
			positiveFound = true
		}
	}
	if positive && !positiveFound {
		return strictPrincipalSearchMatrixSkipf("no positive direct collection was available for %q", criteria[0].match)
	}
	return nil
}

func strictPrincipalSearchMatrixApplyCandidates(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, label string) ([]strictPrincipalSearchMatrixApplyCandidate, error) {
	property := strictPrincipalSearchProperty{space: davNamespace, local: "principal-collection-set", prefix: "D"}
	candidates := []string{state.principal}
	for _, collection := range state.collections {
		candidates = append(candidates, collection.path)
	}
	seenResources := map[string]bool{}
	var output []strictPrincipalSearchMatrixApplyCandidate
	for _, resource := range candidates {
		key := strictHrefPath(resource)
		if seenResources[key] {
			continue
		}
		seenResources[key] = true
		value, err := strictPrincipalSearchMatrixReadProperty(ctx, t, t.Client, resource, property, label+" "+key)
		if err != nil {
			return nil, err
		}
		if !value.present {
			continue
		}
		var collections []*strictPrincipalSearchMatrixCollection
		seenCollections := map[string]bool{}
		for _, hrefNode := range strictPrincipalSearchMatrixChildren(value.node, davNamespace, "href") {
			resolved, err := strictPrincipalSearchResolveResource(t.Client, resource, strictPrincipalSearchMatrixText(hrefNode))
			if err != nil {
				return nil, err
			}
			hrefKey := strictHrefPath(resolved)
			if seenCollections[hrefKey] {
				continue
			}
			seenCollections[hrefKey] = true
			found := false
			for _, collection := range state.collections {
				if collection.key == hrefKey {
					collections = append(collections, collection)
					found = true
					break
				}
			}
			if !found {
				return nil, strictPrincipalSearchMatrixSkipf("apply-to collection %s was not among the discovered principal collections", hrefKey)
			}
		}
		if len(collections) != 0 {
			output = append(output, strictPrincipalSearchMatrixApplyCandidate{resource: resource, collections: collections})
		}
	}
	return output, nil
}

func strictPrincipalSearchMatrixRunApply(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, snapshot strictPrincipalSearchMatrixSnapshot, criteria []strictPrincipalSearchCriterion, label string) error {
	candidates, err := strictPrincipalSearchMatrixApplyCandidates(ctx, t, state, label+" discovery")
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		return strictPrincipalSearchMatrixSkipf("no accessible principal-collection-set referenced a discovered collection")
	}
	positiveFound := false
	exclusionFound := false
	for _, candidate := range candidates {
		union := map[string]bool{}
		directExpected := map[*strictPrincipalSearchMatrixCollection]map[string]bool{}
		usable := true
		for _, collection := range candidate.collections {
			expected, err := strictPrincipalSearchMatrixExpected(snapshot, collection, criteria, state.own)
			if err != nil {
				t.Notef("%s apply-to candidate %s is inconclusive: %v", label, candidate.resource, err)
				usable = false
				break
			}
			directExpected[collection] = expected
			for href := range expected {
				union[href] = true
			}
		}
		if !usable {
			continue
		}
		for _, collection := range candidate.collections {
			if err := strictPrincipalSearchMatrixReport(ctx, t, state, collection.path, criteria, nil, false, directExpected[collection], label+" direct "+collection.key); err != nil {
				return err
			}
		}
		if err := strictPrincipalSearchMatrixReport(ctx, t, state, candidate.resource, criteria, nil, true, union, label+" applied "+strictHrefPath(candidate.resource)); err != nil {
			return err
		}
		if union[state.own] {
			positiveFound = true
		}
		for _, collection := range state.collections {
			if collection.key != strictHrefPath(candidate.resource) {
				continue
			}
			targetExpected, err := strictPrincipalSearchMatrixExpected(snapshot, collection, criteria, state.own)
			if err != nil {
				return err
			}
			if err := strictPrincipalSearchMatrixReport(ctx, t, state, collection.path, criteria, nil, false, targetExpected, label+" target control "+collection.key); err != nil {
				return err
			}
			if targetExpected[state.own] && !union[state.own] && !strictPrincipalSearchMatrixHrefSetsEqual(targetExpected, union) {
				exclusionFound = true
			}
		}
	}
	if !positiveFound {
		return strictPrincipalSearchMatrixSkipf("no apply-to candidate returned the current principal from its referenced collections")
	}
	if !exclusionFound {
		t.Notef("%s reduced coverage: no discovered request collection had a matching member excluded by its principal-collection-set", label)
	}
	return nil
}

func strictPrincipalSearchMatrixSetMixedFour(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, fixture *strictPrincipalSearchFixture, matches []string, label string) (bool, error) {
	property := fixture.property
	inner := xmlEsc(matches[0]) +
		`<` + property.prefix + `:matrix-a>` + xmlEsc(matches[1]) + `</` + property.prefix + `:matrix-a>` +
		`<` + property.prefix + `:matrix-b>` + xmlEsc(matches[2]) + `</` + property.prefix + `:matrix-b>` +
		xmlEsc(matches[3])
	accepted, _, err := strictPrincipalSearchWriteProperty(ctx, t, fixture.client, fixture.principal, property, strictPrincipalSearchValueProperty(property, inner), nil, false, label)
	if err != nil {
		return false, err
	}
	if !accepted {
		return false, nil
	}
	value, err := strictPrincipalSearchMatrixReadProperty(ctx, t, t.Client, fixture.principal, property, label+" read-back")
	if err != nil {
		return false, err
	}
	children := 0
	for _, content := range value.node.content {
		if content.child != nil {
			children++
		}
	}
	if !value.present || children != 2 || !strictPrincipalSearchMatrixSegmentsEqual(value.segments, matches) {
		t.Notef("%s normalized or rejected the four-segment mixed-content shape; that profile is inapplicable", label)
		return false, nil
	}
	return true, nil
}

func strictPrincipalSearchMatrixRestoreDeferred(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState) {
	if state.run.cleaned {
		return
	}
	ctx, cancel := harness.CleanupContext(ctx, 20*time.Second)
	defer cancel()
	if err := strictPrincipalSearchRestoreAll(ctx, t, state.run, "19c.3 deferred fixture restoration"); err != nil {
		t.Errorf("19c.3 deferred fixture restoration: %v", err)
	}
	if !state.baselineSet {
		return
	}
	finalBaseline, err := strictPrincipalSearchMatrixCapture(ctx, t, state, "19c.3 deferred final baseline")
	if err != nil {
		t.Errorf("19c.3 deferred final baseline capture: %v", err)
		return
	}
	if !strictPrincipalSearchMatrixSnapshotsEqual(state.baseline, finalBaseline) {
		t.Errorf("19c.3 deferred final discovered membership/resource/property baseline differs from the original")
	}
}

func strictPrincipalSearchMatrixCoreProfile(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, label string, profile func(strictPrincipalSearchMatrixSnapshot) error) error {
	err := strictPrincipalSearchMatrixRunProfile(ctx, t, state, label, profile)
	if strictPrincipalSearchMatrixIsSkip(err) {
		return harness.NotApplicablef("19c.3 %v", err)
	}
	return err
}

func strictPrincipalSearchMatrixOptionalProfile(ctx context.Context, t *harness.T, state *strictPrincipalSearchMatrixState, label string, profile func(strictPrincipalSearchMatrixSnapshot) error) error {
	err := strictPrincipalSearchMatrixRunProfile(ctx, t, state, label, profile)
	if strictPrincipalSearchMatrixIsSkip(err) {
		t.Notef("19c.3 reduced coverage: %v", err)
		return nil
	}
	return err
}

func strictPrincipalSearchMatrixRunCase(ctx context.Context, t *harness.T) error {
	if t.Feats.CurrentPrincipal == "" {
		return harness.NotApplicablef("19c.3 no current-user principal was discovered")
	}
	if len(t.Feats.PrincipalCollections) == 0 {
		return harness.NotApplicablef("19c.3 no principal collection was discovered")
	}
	principal, err := strictPrincipalSearchResolve(t.Client, t.Feats.CurrentPrincipal)
	if err != nil {
		return harness.NotApplicablef("19c.3 current principal cannot be resolved safely: %v", err)
	}
	state := &strictPrincipalSearchMatrixState{run: &strictPrincipalSearchRun{}, principal: principal, own: strictHrefPath(principal)}
	defer strictPrincipalSearchMatrixRestoreDeferred(ctx, t, state)
	seen := map[string]bool{}
	collectionsCapped := false
	for _, href := range t.Feats.PrincipalCollections {
		path, err := strictPrincipalSearchResolve(t.Client, href)
		if err != nil {
			return harness.NotApplicablef("19c.3 principal collection cannot be resolved safely: %v", err)
		}
		key := strictHrefPath(path)
		if seen[key] {
			continue
		}
		if len(state.collections) == 4 {
			collectionsCapped = true
			break
		}
		seen[key] = true
		discovered, err := strictPrincipalSearchDiscoverCollection(ctx, t, t.Client, path, "19c.3 discovery "+key)
		if err != nil {
			return err
		}
		state.collections = append(state.collections, &strictPrincipalSearchMatrixCollection{path: path, key: key, properties: discovered.properties})
	}
	if collectionsCapped {
		t.Notef("19c.3 reduced coverage: discovery was capped at four unique principal collections")
	}
	seenProperties := map[string]bool{}
	propertiesCapped := false
	for _, collection := range state.collections {
		for _, property := range collection.properties {
			key := strictPrincipalSearchMatrixPropertyKey(property)
			if seenProperties[key] {
				continue
			}
			if len(state.properties) == 4 {
				propertiesCapped = true
				continue
			}
			seenProperties[key] = true
			state.properties = append(state.properties, property)
		}
	}
	if propertiesCapped {
		t.Notef("19c.3 reduced coverage: property discovery was capped at four expanded names")
	}
	if len(state.properties) == 0 {
		return harness.NotApplicablef("19c.3 no searchable principal properties were discovered")
	}
	baseline, err := strictPrincipalSearchMatrixCapture(ctx, t, state, "19c.3 initial baseline")
	if err != nil {
		if strictPrincipalSearchMatrixIsSkip(err) {
			return harness.NotApplicablef("19c.3 %v", err)
		}
		return err
	}
	state.baseline = baseline
	state.baselineSet = true
	var candidates []strictPrincipalSearchProperty
	for _, property := range state.properties {
		for _, collection := range state.collections {
			resource, ok := baseline.collections[collection.key].resources[state.own]
			if ok && resource.principal && strictPrincipalSearchMatrixHasProperty(collection, property) {
				candidates = append(candidates, property)
				break
			}
		}
	}
	for index, property := range candidates {
		if len(state.fixtures) >= 2 {
			break
		}
		token := t.Fixtures.Path(fmt.Sprintf("principal-search-matrix-probe-%d", index))
		fixture, err := strictPrincipalSearchProbeFixture(ctx, t, t.Client, principal, property, token, fmt.Sprintf("19c.3 probe %s", property.local))
		if err != nil {
			return err
		}
		if fixture != nil {
			state.fixtures = append(state.fixtures, fixture)
			state.run.fixtures = append(state.run.fixtures, fixture)
		}
	}
	if len(state.fixtures) < 2 {
		return harness.NotApplicablef("19c.3 fewer than two discovered searchable properties accepted unique writable fixtures; AND profiles cannot be verified")
	}
	first := state.fixtures[0]
	second := state.fixtures[1]
	absent := t.Fixtures.Path("principal-search-matrix-absent")
	unsupported := strictPrincipalSearchProperty{space: "urn:caldavtest:unsupported-principal-search", local: "unsupported", prefix: "X"}
	private := strictPrincipalSearchProperty{space: "urn:caldavtest:inaccessible-return", local: "private", prefix: "X"}
	singleCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: first.match}}
	if err := strictPrincipalSearchMatrixCoreProfile(ctx, t, state, "19c.3 single exact result", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		collections, err := strictPrincipalSearchMatrixCollectionsWithOwn(snapshot, state, singleCriteria)
		if err != nil {
			return err
		}
		if err := strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, collections, singleCriteria, nil, true, "19c.3 single positive"); err != nil {
			return err
		}
		negativeCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: absent}}
		return strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, state.collections, negativeCriteria, nil, false, "19c.3 single negative")
	}); err != nil {
		return err
	}
	andCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: first.match}, {properties: []strictPrincipalSearchProperty{second.property}, match: second.match}}
	if err := strictPrincipalSearchMatrixCoreProfile(ctx, t, state, "19c.3 AND property-search elements", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		collections, err := strictPrincipalSearchMatrixCollectionsWithOwn(snapshot, state, andCriteria)
		if err != nil {
			return err
		}
		if err := strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, collections, andCriteria, nil, true, "19c.3 AND elements positive"); err != nil {
			return err
		}
		negativeCriteria := []strictPrincipalSearchCriterion{andCriteria[0], {properties: []strictPrincipalSearchProperty{second.property}, match: absent}}
		return strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, state.collections, negativeCriteria, nil, false, "19c.3 AND elements negative")
	}); err != nil {
		return err
	}
	if err := strictPrincipalSearchMatrixCoreProfile(ctx, t, state, "19c.3 unsupported AND", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		criteria := []strictPrincipalSearchCriterion{singleCriteria[0], {properties: []strictPrincipalSearchProperty{unsupported}, match: absent}}
		return strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, state.collections, criteria, nil, false, "19c.3 unsupported AND")
	}); err != nil {
		return err
	}
	shared := t.Fixtures.Path("principal-search-matrix-shared")
	changed, err := strictPrincipalSearchSetSimple(ctx, t, first, shared, "19c.3 shared first property")
	if err != nil {
		return err
	}
	if !changed {
		return harness.NotApplicablef("19c.3 first property became unavailable before the within-prop AND profile")
	}
	changed, err = strictPrincipalSearchSetSimple(ctx, t, second, shared, "19c.3 shared second property")
	if err != nil {
		return err
	}
	if !changed {
		return harness.NotApplicablef("19c.3 second property became unavailable before the within-prop AND profile")
	}
	withinCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property, second.property}, match: shared}}
	if err := strictPrincipalSearchMatrixCoreProfile(ctx, t, state, "19c.3 AND within one prop positive", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		collections, err := strictPrincipalSearchMatrixCollectionsWithOwn(snapshot, state, withinCriteria)
		if err != nil {
			return err
		}
		return strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, collections, withinCriteria, nil, true, "19c.3 AND within prop positive")
	}); err != nil {
		return err
	}
	changedToken := t.Fixtures.Path("principal-search-matrix-changed")
	changed, err = strictPrincipalSearchSetSimple(ctx, t, second, changedToken, "19c.3 within-prop negative fixture")
	if err != nil {
		return err
	}
	if !changed {
		return harness.NotApplicablef("19c.3 second property became unavailable before the within-prop negative profile")
	}
	if err := strictPrincipalSearchMatrixCoreProfile(ctx, t, state, "19c.3 AND within one prop negative", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		return strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, state.collections, withinCriteria, nil, false, "19c.3 AND within prop negative")
	}); err != nil {
		return err
	}
	applyCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: shared}}
	if err := strictPrincipalSearchMatrixOptionalProfile(ctx, t, state, "19c.3 apply-to collection set", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		return strictPrincipalSearchMatrixRunApply(ctx, t, state, snapshot, applyCriteria, "19c.3 apply-to")
	}); err != nil {
		return err
	}
	returnCriteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: shared}}
	if err := strictPrincipalSearchMatrixOptionalProfile(ctx, t, state, "19c.3 requested return properties", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		collections, err := strictPrincipalSearchMatrixCollectionsWithOwn(snapshot, state, returnCriteria)
		if err != nil {
			return err
		}
		return strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, collections, returnCriteria, []strictPrincipalSearchProperty{first.property, second.property, private}, true, "19c.3 requested returns")
	}); err != nil {
		return err
	}
	mixedMatches := []string{t.Fixtures.Path("principal-search-matrix-mixed-a"), t.Fixtures.Path("principal-search-matrix-mixed-b"), t.Fixtures.Path("principal-search-matrix-mixed-c"), t.Fixtures.Path("principal-search-matrix-mixed-d")}
	mixedOK, err := strictPrincipalSearchMatrixSetMixedFour(ctx, t, state, first, mixedMatches, "19c.3 mixed fixture")
	if err != nil {
		return err
	}
	if !mixedOK {
		t.Notef("19c.3 reduced coverage: no writable searchable property preserved four contiguous segments across two child elements")
	} else if err := strictPrincipalSearchMatrixOptionalProfile(ctx, t, state, "19c.3 mixed-content segments", func(snapshot strictPrincipalSearchMatrixSnapshot) error {
		for _, match := range mixedMatches {
			criteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: match}}
			collections, err := strictPrincipalSearchMatrixCollectionsWithOwn(snapshot, state, criteria)
			if err != nil {
				return err
			}
			if err := strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, collections, criteria, []strictPrincipalSearchProperty{first.property, private}, true, "19c.3 mixed segment "+match); err != nil {
				return err
			}
		}
		joined := []string{mixedMatches[0] + mixedMatches[1], mixedMatches[1] + mixedMatches[2], mixedMatches[2] + mixedMatches[3], strings.Join(mixedMatches, "")}
		for _, match := range joined {
			criteria := []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{first.property}, match: match}}
			if err := strictPrincipalSearchMatrixRunDirect(ctx, t, state, snapshot, state.collections, criteria, nil, false, "19c.3 mixed noncontiguous "+match); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := strictPrincipalSearchRestoreAll(ctx, t, state.run, "19c.3 fixture restoration"); err != nil {
		return err
	}
	state.run.cleaned = true
	finalBaseline, err := strictPrincipalSearchMatrixCapture(ctx, t, state, "19c.3 final baseline")
	if err != nil {
		return err
	}
	if !strictPrincipalSearchMatrixSnapshotsEqual(state.baseline, finalBaseline) {
		t.Errorf("19c.3 final discovered membership/resource/property baseline differs from the original")
		return fmt.Errorf("final baseline differs")
	}
	t.Notef("19c.3 exact AND, apply-to, requested-return, mixed-segment, unsupported-property, and original-baseline profiles completed")
	return nil
}
