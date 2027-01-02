package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictPrincipalMatchCaseID = "19c.1-principal-match-self-matrix"

var strictPrincipalMatchProperties = []strictPrincipalSearchProperty{
	{space: davNamespace, local: "resourcetype", prefix: "D"},
	{space: davNamespace, local: "principal-URL", prefix: "D"},
	{space: davNamespace, local: "displayname", prefix: "D"},
	{space: davNamespace, local: "group-membership", prefix: "D"},
}

type strictPrincipalMatchInconclusive struct {
	reason string
}

func (e *strictPrincipalMatchInconclusive) Error() string { return e.reason }

func strictPrincipalMatchSkipf(format string, args ...any) error {
	return &strictPrincipalMatchInconclusive{reason: fmt.Sprintf(format, args...)}
}

func strictPrincipalMatchIsSkip(err error) bool {
	var target *strictPrincipalMatchInconclusive
	return errors.As(err, &target)
}

type strictPrincipalMatchValue struct {
	code int
	node *strictXMLNode
}

type strictPrincipalMatchResource struct {
	path        string
	key         string
	canonical   string
	depth       int
	principal   bool
	collection  bool
	memberships []string
	properties  map[string]strictPrincipalMatchValue
}

type strictPrincipalMatchIdentityState struct {
	matches   map[string]int
	resources map[string]strictPrincipalMatchResource
}

type strictPrincipalMatchTarget struct {
	root       string
	path       string
	before     map[string]strictPrincipalMatchResource
	expected   map[string]strictPrincipalMatchResource
	nonmatches int
	groups     int
	indirect   int
	nested     int
}

func strictPrincipalMatchPath(value string) string {
	path := strictHrefPath(value)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return path
}

func strictPrincipalMatchPropfindBody() []byte {
	properties := make([]string, 0, len(strictPrincipalMatchProperties))
	for _, property := range strictPrincipalMatchProperties {
		properties = append(properties, strictPrincipalSearchEmptyProperty(property))
	}
	return dav.PropfindBody(false, properties...)
}

func strictPrincipalMatchPropfind(ctx context.Context, t *harness.T, cl *client.Client, path, depth, label string) (*client.Response, error) {
	response, err := cl.Do(ctx, client.Request{
		Method: "PROPFIND", Path: path, Body: strictPrincipalMatchPropfindBody(),
		Headers: map[string]string{"Depth": depth, "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true,
	})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return response, strictPrincipalMatchSkipf("%s returned HTTP %d, want 207", label, response.Status)
	}
	return response, nil
}

func strictPrincipalMatchParseProperties(response *strictXMLNode) (map[string]strictPrincipalMatchValue, error) {
	wanted := map[string]bool{}
	for _, property := range strictPrincipalMatchProperties {
		wanted[strictPrincipalSearchPropertyKey(property)] = true
	}
	values := map[string]strictPrincipalMatchValue{}
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		code, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
		if err != nil {
			return nil, err
		}
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		if prop == nil {
			return nil, fmt.Errorf("propstat omitted DAV:prop")
		}
		for _, child := range prop.Children {
			key := strictPrincipalSearchKey(child.Name.Space, child.Name.Local)
			if !wanted[key] {
				continue
			}
			if _, exists := values[key]; exists {
				return nil, fmt.Errorf("duplicate propstat for {%s}%s", child.Name.Space, child.Name.Local)
			}
			values[key] = strictPrincipalMatchValue{code: code, node: child}
		}
	}
	return values, nil
}

func strictPrincipalMatchProperty(resource strictPrincipalMatchResource, local string) strictPrincipalMatchValue {
	return resource.properties[strictPrincipalSearchKey(davNamespace, local)]
}

func strictPrincipalMatchResourceFromNode(cl *client.Client, response *client.Response, node *strictXMLNode) (strictPrincipalMatchResource, error) {
	resource := strictPrincipalMatchResource{properties: map[string]strictPrincipalMatchValue{}}
	href := strictXMLText(strictXMLFirst(node, davNamespace, "href"))
	if href == "" {
		return resource, fmt.Errorf("response omitted DAV:href")
	}
	resolved, err := strictPrincipalSearchResolveResponse(cl, response, href)
	if err != nil {
		return resource, err
	}
	resource.path = resolved
	resource.key = strictPrincipalMatchPath(resolved)
	resource.properties, err = strictPrincipalMatchParseProperties(node)
	if err != nil {
		return resource, err
	}
	resourceType := strictPrincipalMatchProperty(resource, "resourcetype")
	if resourceType.code == http.StatusOK && resourceType.node != nil {
		resource.principal = strictXMLFirst(resourceType.node, davNamespace, "principal") != nil
		resource.collection = strictXMLFirst(resourceType.node, davNamespace, "collection") != nil
	}
	principalURL := strictPrincipalMatchProperty(resource, "principal-URL")
	if principalURL.code == http.StatusOK && principalURL.node != nil {
		hrefs := strictXMLHrefs(principalURL.node)
		if len(hrefs) != 1 || len(principalURL.node.Children) != 1 {
			return resource, fmt.Errorf("%s principal-URL must contain exactly one DAV:href", resource.key)
		}
		canonical, err := strictPrincipalSearchResolveResource(cl, resource.path, hrefs[0])
		if err != nil {
			return resource, err
		}
		resource.canonical = strictPrincipalMatchPath(canonical)
	}
	membership := strictPrincipalMatchProperty(resource, "group-membership")
	if membership.code == http.StatusOK && membership.node != nil {
		for _, child := range membership.node.Children {
			if child.Name.Space != davNamespace || child.Name.Local != "href" {
				return resource, fmt.Errorf("%s group-membership contains {%s}%s", resource.key, child.Name.Space, child.Name.Local)
			}
			resolvedMembership, err := strictPrincipalSearchResolveResource(cl, resource.path, strictXMLText(child))
			if err != nil {
				return resource, err
			}
			resource.memberships = append(resource.memberships, strictPrincipalMatchPath(resolvedMembership))
		}
	}
	return resource, nil
}

func strictPrincipalMatchParseMultistatus(cl *client.Client, response *client.Response) (map[string]strictPrincipalMatchResource, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, fmt.Errorf("response root is not DAV:multistatus")
	}
	resources := map[string]strictPrincipalMatchResource{}
	for _, node := range strictXMLChildren(root, davNamespace, "response") {
		resource, err := strictPrincipalMatchResourceFromNode(cl, response, node)
		if err != nil {
			return nil, err
		}
		if _, exists := resources[resource.key]; exists {
			return nil, fmt.Errorf("duplicate response href %s", resource.key)
		}
		resources[resource.key] = resource
	}
	return resources, nil
}

func strictPrincipalMatchReadResource(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (strictPrincipalMatchResource, error) {
	response, err := strictPrincipalMatchPropfind(ctx, t, cl, path, "0", label)
	if err != nil {
		return strictPrincipalMatchResource{}, err
	}
	resources, err := strictPrincipalMatchParseMultistatus(cl, response)
	if err != nil {
		return strictPrincipalMatchResource{}, err
	}
	key := strictPrincipalMatchPath(path)
	resource, ok := resources[key]
	if !ok && len(resources) == 1 {
		for _, candidate := range resources {
			resource = candidate
			ok = true
		}
		t.Notef("%s accepted canonical response href %s for %s", label, resource.key, key)
	}
	if !ok || len(resources) != 1 {
		return strictPrincipalMatchResource{}, fmt.Errorf("%s returned %d responses and target presence %v, want only %s", label, len(resources), ok, key)
	}
	return resource, nil
}

func strictPrincipalMatchIdentity(ctx context.Context, t *harness.T, cl *client.Client, own string) (*strictPrincipalMatchIdentityState, error) {
	resolvedOwn, err := strictPrincipalSearchResolve(cl, own)
	if err != nil {
		return nil, strictPrincipalMatchSkipf("current principal cannot be resolved safely: %v", err)
	}
	identity := &strictPrincipalMatchIdentityState{matches: map[string]int{}, resources: map[string]strictPrincipalMatchResource{}}
	type queueItem struct {
		path  string
		depth int
	}
	queue := []queueItem{{path: resolvedOwn}}
	visited := map[string]bool{}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		key := strictPrincipalMatchPath(item.path)
		if visited[key] {
			continue
		}
		visited[key] = true
		resource, err := strictPrincipalMatchReadResource(ctx, t, cl, item.path, fmt.Sprintf("19c.1 identity Depth 0 %s", key))
		if err != nil {
			return nil, err
		}
		resourceType := strictPrincipalMatchProperty(resource, "resourcetype")
		membership := strictPrincipalMatchProperty(resource, "group-membership")
		if !resource.principal || resourceType.code != http.StatusOK || resource.canonical == "" || membership.code != http.StatusOK {
			return nil, strictPrincipalMatchSkipf("identity fixture %s lacks successful principal resourcetype, principal-URL, or group-membership", key)
		}
		if _, exists := identity.matches[resource.canonical]; exists {
			continue
		}
		identity.matches[resource.canonical] = item.depth
		identity.resources[resource.canonical] = resource
		if len(identity.resources) > 64 {
			return nil, strictPrincipalMatchSkipf("current-user transitive group closure exceeds 64 principals")
		}
		memberships := append([]string(nil), resource.memberships...)
		sort.Strings(memberships)
		for _, member := range memberships {
			queue = append(queue, queueItem{path: member, depth: item.depth + 1})
		}
	}
	if len(identity.resources) == 0 {
		return nil, strictPrincipalMatchSkipf("current-user principal identity is empty")
	}
	return identity, nil
}

func strictPrincipalMatchEnumerate(ctx context.Context, t *harness.T, cl *client.Client, collection string) (string, map[string]strictPrincipalMatchResource, error) {
	resolvedRoot, err := strictPrincipalSearchResolve(cl, collection)
	if err != nil {
		return "", nil, strictPrincipalMatchSkipf("principal collection cannot be resolved safely: %v", err)
	}
	root := strictPrincipalMatchPath(resolvedRoot)
	resources := map[string]strictPrincipalMatchResource{}
	type queueItem struct {
		path  string
		depth int
	}
	queue := []queueItem{{path: resolvedRoot}}
	visited := map[string]bool{}
	for len(queue) > 0 {
		item := queue[0]
		queue = queue[1:]
		path := item.path
		key := strictPrincipalMatchPath(path)
		if visited[key] {
			continue
		}
		visited[key] = true
		response, err := strictPrincipalMatchPropfind(ctx, t, cl, path, "1", "19c.1 enumerate Depth 1 "+key)
		if err != nil {
			return "", nil, err
		}
		members, err := strictPrincipalMatchParseMultistatus(cl, response)
		if err != nil {
			return "", nil, err
		}
		rootResource, ok := members[key]
		if !ok {
			return "", nil, fmt.Errorf("enumeration %s omitted its target response", key)
		}
		if strictPrincipalMatchProperty(rootResource, "resourcetype").code != http.StatusOK || !rootResource.collection {
			return "", nil, strictPrincipalMatchSkipf("enumeration target %s is not a readable DAV collection", key)
		}
		rootResource.depth = item.depth
		resources[key] = rootResource
		keys := make([]string, 0, len(members))
		for memberKey := range members {
			keys = append(keys, memberKey)
		}
		sort.Strings(keys)
		for _, memberKey := range keys {
			if memberKey == key {
				continue
			}
			member := members[memberKey]
			if strictPrincipalMatchProperty(member, "resourcetype").code != http.StatusOK {
				return "", nil, strictPrincipalMatchSkipf("enumeration member %s lacks successful resourcetype", memberKey)
			}
			member.depth = item.depth + 1
			if existing, exists := resources[memberKey]; exists {
				if existing.depth <= member.depth {
					continue
				}
			}
			resources[memberKey] = member
			if member.collection {
				queue = append(queue, queueItem{path: member.path, depth: member.depth})
			}
		}
		if len(resources) > 512 {
			return "", nil, strictPrincipalMatchSkipf("principal collection %s exceeds 512 discovered resources", root)
		}
	}
	return root, resources, nil
}

func strictPrincipalMatchMakeTarget(root string, resources map[string]strictPrincipalMatchResource, identity *strictPrincipalMatchIdentityState) (strictPrincipalMatchTarget, bool, error) {
	target := strictPrincipalMatchTarget{root: root, path: resources[root].path, before: resources, expected: map[string]strictPrincipalMatchResource{}}
	for key, resource := range resources {
		if key == root || !resource.principal {
			continue
		}
		if resource.canonical == "" {
			return target, false, strictPrincipalMatchSkipf("principal member %s lacks a successful principal-URL", key)
		}
		depth, matches := identity.matches[resource.canonical]
		if !matches {
			target.nonmatches++
			continue
		}
		target.expected[key] = resource
		if depth > 0 {
			target.groups++
		}
		if depth > 1 {
			target.indirect++
		}
		if resource.depth > 1 {
			target.nested++
		}
	}
	if len(target.expected)+target.nonmatches == 0 {
		return target, false, nil
	}
	return target, true, nil
}

func strictPrincipalMatchReportBody() []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:principal-match xmlns:D="DAV:"><D:self/><D:prop>`)
	for _, property := range strictPrincipalMatchProperties {
		body.WriteString(strictPrincipalSearchEmptyProperty(property))
	}
	body.WriteString(`</D:prop></D:principal-match>`)
	return []byte(body.String())
}

func strictPrincipalMatchHrefValues(cl *client.Client, resourcePath string, node *strictXMLNode) ([]string, error) {
	if node == nil {
		return nil, fmt.Errorf("missing href property")
	}
	values := []string{}
	for _, child := range node.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" {
			return nil, fmt.Errorf("unexpected href-property child {%s}%s", child.Name.Space, child.Name.Local)
		}
		resolved, err := strictPrincipalSearchResolveResource(cl, resourcePath, strictXMLText(child))
		if err != nil {
			return nil, err
		}
		values = append(values, strictPrincipalMatchPath(resolved))
	}
	return values, nil
}

func strictPrincipalMatchResourceTypeValues(node *strictXMLNode) ([]string, error) {
	if node == nil {
		return nil, fmt.Errorf("missing resourcetype")
	}
	if strings.TrimSpace(node.Text) != "" {
		return nil, fmt.Errorf("resourcetype contains text")
	}
	values := []string{}
	for _, child := range node.Children {
		values = append(values, child.Name.Space+"\x00"+child.Name.Local)
	}
	sort.Strings(values)
	return values, nil
}

func strictPrincipalMatchPropertyEqual(cl *client.Client, resourcePath, local string, a, b strictPrincipalMatchValue) (bool, error) {
	if a.code != b.code {
		return false, nil
	}
	if a.code != http.StatusOK {
		return true, nil
	}
	switch local {
	case "principal-URL", "group-membership":
		aValues, err := strictPrincipalMatchHrefValues(cl, resourcePath, a.node)
		if err != nil {
			return false, err
		}
		bValues, err := strictPrincipalMatchHrefValues(cl, resourcePath, b.node)
		if err != nil {
			return false, err
		}
		return strictHrefSetEqual(aValues, bValues), nil
	case "resourcetype":
		aValues, err := strictPrincipalMatchResourceTypeValues(a.node)
		if err != nil {
			return false, err
		}
		bValues, err := strictPrincipalMatchResourceTypeValues(b.node)
		if err != nil {
			return false, err
		}
		return strings.Join(aValues, ",") == strings.Join(bValues, ","), nil
	default:
		return strictNotificationXMLEqual(a.node, b.node), nil
	}
}

func strictPrincipalMatchResourcesEqual(cl *client.Client, a, b strictPrincipalMatchResource) (bool, error) {
	if a.key != b.key || a.canonical != b.canonical || a.depth != b.depth || a.principal != b.principal || a.collection != b.collection || !strictHrefSetEqual(a.memberships, b.memberships) {
		return false, nil
	}
	keys := map[string]bool{}
	for key := range a.properties {
		keys[key] = true
	}
	for key := range b.properties {
		keys[key] = true
	}
	for key := range keys {
		aValue, aOK := a.properties[key]
		bValue, bOK := b.properties[key]
		if !aOK || !bOK {
			return false, nil
		}
		parts := strings.SplitN(key, "\x00", 2)
		equal, err := strictPrincipalMatchPropertyEqual(cl, a.path, parts[1], aValue, bValue)
		if err != nil || !equal {
			return false, err
		}
	}
	return true, nil
}

func strictPrincipalMatchSnapshotsEqual(cl *client.Client, a, b map[string]strictPrincipalMatchResource) (bool, error) {
	if len(a) != len(b) {
		return false, nil
	}
	for key, aResource := range a {
		bResource, ok := b[key]
		if !ok {
			return false, nil
		}
		equal, err := strictPrincipalMatchResourcesEqual(cl, aResource, bResource)
		if err != nil || !equal {
			return false, err
		}
	}
	return true, nil
}

func strictPrincipalMatchFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictPrincipalMatchRunReport(ctx context.Context, t *harness.T, cl *client.Client, target strictPrincipalMatchTarget) (result error) {
	label := "19c.1 principal-match self " + target.root
	defer func() {
		_, after, err := strictPrincipalMatchEnumerate(ctx, t, cl, target.path)
		if err != nil {
			if result == nil {
				result = err
			} else {
				t.Notef("%s post-REPORT baseline verification failed: %v", label, err)
			}
			return
		}
		equal, err := strictPrincipalMatchSnapshotsEqual(cl, target.before, after)
		if err == nil && equal {
			return
		}
		if err == nil {
			err = fmt.Errorf("REPORT changed the discovered principal/membership/property baseline")
		}
		baselineErr := strictPrincipalMatchFail(t, label, err)
		if result == nil {
			result = baselineErr
		} else {
			t.Notef("%s additional baseline failure: %v", label, baselineErr)
		}
	}()
	response, err := cl.Do(ctx, client.Request{
		Method: "REPORT", Path: target.path, Body: strictPrincipalMatchReportBody(),
		Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true,
	})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		return strictPrincipalMatchFail(t, label, fmt.Errorf("returned HTTP %d, want 207", response.Status))
	}
	actual, err := strictPrincipalMatchParseMultistatus(cl, response)
	if err != nil {
		return strictPrincipalMatchFail(t, label, err)
	}
	missing := []string{}
	unexpected := []string{}
	for key := range target.expected {
		if _, ok := actual[key]; !ok {
			missing = append(missing, key)
		}
	}
	for key := range actual {
		if _, ok := target.expected[key]; !ok {
			unexpected = append(unexpected, key)
		}
	}
	if len(missing) != 0 || len(unexpected) != 0 {
		sort.Strings(missing)
		sort.Strings(unexpected)
		return strictPrincipalMatchFail(t, label, fmt.Errorf("response href set differs: missing %v unexpected %v", missing, unexpected))
	}
	keys := make([]string, 0, len(target.expected))
	for key := range target.expected {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		baseline := target.expected[key]
		returned := actual[key]
		for _, property := range strictPrincipalMatchProperties {
			propertyKey := strictPrincipalSearchPropertyKey(property)
			baselineValue, baselineOK := baseline.properties[propertyKey]
			returnedValue, returnedOK := returned.properties[propertyKey]
			if !baselineOK || !returnedOK {
				return strictPrincipalMatchFail(t, label, fmt.Errorf("response %s omitted requested {%s}%s propstat", key, property.space, property.local))
			}
			equal, err := strictPrincipalMatchPropertyEqual(cl, baseline.path, property.local, baselineValue, returnedValue)
			if err != nil {
				return strictPrincipalMatchFail(t, label, fmt.Errorf("response %s property {%s}%s: %v", key, property.space, property.local, err))
			}
			if !equal {
				return strictPrincipalMatchFail(t, label, fmt.Errorf("response %s requested {%s}%s differs from PROPFIND baseline", key, property.space, property.local))
			}
		}
	}
	return nil
}

func strictPrincipalMatchVerifyIdentityBaseline(ctx context.Context, t *harness.T, cl *client.Client, identity *strictPrincipalMatchIdentityState) error {
	keys := make([]string, 0, len(identity.resources))
	for key := range identity.resources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		baseline := identity.resources[key]
		current, err := strictPrincipalMatchReadResource(ctx, t, cl, baseline.path, "19c.1 identity baseline "+key)
		if err != nil {
			return err
		}
		equal, err := strictPrincipalMatchResourcesEqual(cl, baseline, current)
		if err != nil {
			return strictPrincipalMatchFail(t, "19c.1 identity baseline "+key, err)
		}
		if !equal {
			return strictPrincipalMatchFail(t, "19c.1 identity baseline "+key, fmt.Errorf("REPORT changed current-user principal or group state"))
		}
	}
	return nil
}

func strictPrincipalMatchRunCase(ctx context.Context, t *harness.T) error {
	if t.Feats.CurrentPrincipal == "" {
		return harness.NotApplicablef("19c.1 no current-user principal was discovered")
	}
	identity, err := strictPrincipalMatchIdentity(ctx, t, t.Client, t.Feats.CurrentPrincipal)
	if err != nil {
		if strictPrincipalMatchIsSkip(err) {
			return harness.NotApplicablef("19c.1 %v", err)
		}
		return err
	}
	seen := map[string]bool{}
	var targets []strictPrincipalMatchTarget
	for _, collection := range t.Feats.PrincipalCollections {
		resolved, err := strictPrincipalSearchResolve(t.Client, collection)
		if err != nil {
			t.Notef("19c.1 skipped unsafe principal collection %q: %v", collection, err)
			continue
		}
		key := strictPrincipalMatchPath(resolved)
		if seen[key] {
			continue
		}
		seen[key] = true
		root, resources, err := strictPrincipalMatchEnumerate(ctx, t, t.Client, resolved)
		if err != nil {
			if strictPrincipalMatchIsSkip(err) {
				t.Notef("19c.1 reduced coverage: %v", err)
				continue
			}
			return err
		}
		target, usable, err := strictPrincipalMatchMakeTarget(root, resources, identity)
		if err != nil {
			t.Notef("19c.1 reduced coverage: %v", err)
			continue
		}
		if !usable {
			t.Notef("19c.1 collection %s is inconclusive because it contains no principal members", root)
			continue
		}
		target.path = resolved
		targets = append(targets, target)
	}
	if len(targets) == 0 {
		return harness.NotApplicablef("19c.1 no discovered principal collection contained a principal member")
	}
	matches, nonmatches, groups, indirect, nested := 0, 0, 0, 0, 0
	for _, target := range targets {
		matches += len(target.expected)
		nonmatches += target.nonmatches
		groups += target.groups
		indirect += target.indirect
		nested += target.nested
	}
	if matches == 0 {
		return harness.NotApplicablef("19c.1 no discovered principal collection contained a matching principal")
	}
	if nonmatches == 0 {
		return harness.NotApplicablef("19c.1 no discovered principal collection contained a verified nonmatching principal")
	}
	if nested == 0 {
		return harness.NotApplicablef("19c.1 no discovered principal collection contained a nested matching principal")
	}
	for _, target := range targets {
		reportErr := strictPrincipalMatchRunReport(ctx, t, t.Client, target)
		identityErr := strictPrincipalMatchVerifyIdentityBaseline(ctx, t, t.Client, identity)
		if reportErr != nil {
			if identityErr != nil {
				t.Notef("19c.1 additional identity-baseline failure: %v", identityErr)
			}
			return reportErr
		}
		if identityErr != nil {
			return identityErr
		}
	}
	if groups == 0 {
		t.Notef("19c.1 reduced coverage: no matching group principal was present in the selected collections")
	}
	if indirect == 0 {
		t.Notef("19c.1 reduced coverage: no indirect matching group was present in the selected collections")
	}
	t.Notef("19c.1 principal-match self completed across %d collections with %d matches (%d groups, %d indirect, %d nested), %d verified nonmatches, requested-property comparisons, and unchanged read-only baselines", len(targets), matches, groups, indirect, nested, nonmatches)
	return nil
}
