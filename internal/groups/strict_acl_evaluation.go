package groups

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictACEvaluationState struct {
	home             string
	homeBaseline     map[string]string
	paths            []string
	sentinel         string
	sentinelBody     []byte
	sentinelResource *strictACEvaluationResource
	baseline         map[string]*strictACEvaluationResource
	identity         *strictACEvaluationIdentity
	principal        string
	aggregate        strictACEvaluationKey
	expanded         []strictACEvaluationKey
	grantCurrent     map[string]map[strictACEvaluationKey]bool
	directSource     string
	directTarget     string
	inheritedRoot    string
	inheritedSource  string
	inheritedTarget  string
	cleaned          bool
	cleanupAttempted bool
}

type strictACEvaluationProfile struct {
	name        string
	inherited   bool
	sourceOrder string
	targetOrder string
	expanded    bool
	optional    bool
}

func strictACEvaluationFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictACEvaluationSetupError(err error) error {
	var inconclusive *strictACEvaluationInconclusive
	if errors.As(err, &inconclusive) {
		return harness.NotApplicablef("19c.5 %v", err)
	}
	return err
}

func strictACEvaluationChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictACEvaluationResponse(t *harness.T, cl *client.Client, response *client.Response, path, label string) (*strictXMLNode, error) {
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return nil, strictACEvaluationSkipf("%s returned HTTP %d", label, response.Status)
	}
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
	var target *strictXMLNode
	seen := map[string]bool{}
	requestPath := strictCurrentPrincipalResponsePath(response, path)
	for _, node := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(node, davNamespace, "href"))
		if href == "" {
			return nil, fmt.Errorf("%s response omitted DAV:href", label)
		}
		resolved, err := strictPrincipalSearchResolveResponse(cl, response, href)
		if err != nil {
			return nil, err
		}
		key := strictPrincipalMatchPath(resolved)
		if seen[key] {
			return nil, fmt.Errorf("%s returned duplicate response href %s", label, key)
		}
		seen[key] = true
		if key == strictPrincipalMatchPath(requestPath) {
			target = node
		}
	}
	if target == nil || len(seen) != 1 {
		return nil, fmt.Errorf("%s returned %d responses and target presence %v, want only %s", label, len(seen), target != nil, requestPath)
	}
	return target, nil
}

func strictACEvaluationReadResource(ctx context.Context, t *harness.T, path, label string) (*strictACEvaluationResource, error) {
	body := dav.PropfindBody(false,
		"<D:supported-privilege-set/>", "<D:acl/>", "<D:acl-restrictions/>",
		"<D:owner/>", "<D:group/>", "<D:resourcetype/>", "<D:inherited-acl-set/>")
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: body, Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	target, err := strictACEvaluationResponse(t, t.Client, response, path, label)
	if err != nil {
		return nil, err
	}
	resource := &strictACEvaluationResource{path: strictPrincipalMatchPath(path)}
	supported, _, err := strictACEvaluationRequireProperty(target, davNamespace, "supported-privilege-set", http.StatusOK)
	if err != nil {
		return nil, err
	}
	resource.tree, err = strictACEvaluationParseTree(supported)
	if err != nil {
		return nil, strictACEvaluationFail(t, label+" supported-privilege-set", err)
	}
	acl, _, err := strictACEvaluationRequireProperty(target, davNamespace, "acl", http.StatusOK)
	if err != nil {
		return nil, err
	}
	resource.acl = acl
	resource.aces, err = strictACEvaluationParseACL(acl, t.Client, path, resource.tree)
	if err != nil {
		return nil, strictACEvaluationFail(t, label+" acl", err)
	}
	restrictions, code, err := strictACEvaluationRequireProperty(target, davNamespace, "acl-restrictions", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if code == http.StatusOK {
		resource.grantOnly = strictXMLFirst(restrictions, davNamespace, "grant-only") != nil
		resource.denyBeforeGrant = strictXMLFirst(restrictions, davNamespace, "deny-before-grant") != nil
	}
	for _, property := range []struct {
		local string
		dest  *[]string
	}{{"owner", &resource.owner}, {"group", &resource.group}, {"inherited-acl-set", &resource.inheritedACLSet}} {
		value, code, err := strictACEvaluationRequireProperty(target, davNamespace, property.local, http.StatusOK, http.StatusNotFound)
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			continue
		}
		for _, href := range strictXMLHrefs(value) {
			resolved, err := strictPrincipalSearchResolveResource(t.Client, path, href)
			if err != nil {
				return nil, strictACEvaluationFail(t, label+" "+property.local, err)
			}
			*property.dest = append(*property.dest, strictPrincipalMatchPath(resolved))
		}
	}
	resourceType, _, err := strictACEvaluationRequireProperty(target, davNamespace, "resourcetype", http.StatusOK)
	if err != nil {
		return nil, err
	}
	resource.principalResource = strictXMLFirst(resourceType, davNamespace, "principal") != nil
	return resource, nil
}

func strictACEvaluationReadCurrent(ctx context.Context, t *harness.T, resource *strictACEvaluationResource, label string) error {
	response, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: resource.path, Body: dav.PropfindBody(false, "<D:current-user-privilege-set/>"), Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	target, err := strictACEvaluationResponse(t, t.Client2, response, resource.path, label)
	if err != nil {
		return err
	}
	property, _, err := strictACEvaluationRequireProperty(target, davNamespace, "current-user-privilege-set", http.StatusOK)
	if err != nil {
		return err
	}
	current, err := strictACEvaluationParseCurrent(property, resource.tree)
	if err != nil {
		return strictACEvaluationFail(t, label, err)
	}
	resource.current = current
	return nil
}

func strictACEvaluationSecondIdentity(ctx context.Context, t *harness.T) (*strictACEvaluationIdentity, string, error) {
	response, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: "/", Body: dav.PropfindBody(false, "<D:current-user-principal/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, "", err
	}
	target, err := strictACEvaluationResponse(t, t.Client2, response, "/", "19c.5 second-principal discovery")
	if err != nil {
		return nil, "", err
	}
	property, _, err := strictACEvaluationRequireProperty(target, davNamespace, "current-user-principal", http.StatusOK)
	if err != nil {
		return nil, "", err
	}
	hrefs := strictXMLHrefs(property)
	if len(hrefs) != 1 || len(property.Children) != 1 || strings.TrimSpace(hrefs[0]) == "" {
		return nil, "", strictACEvaluationFail(t, "19c.5 second-principal discovery", fmt.Errorf("current-user-principal requires one nonempty href"))
	}
	principal, err := strictPrincipalSearchResolveResponse(t.Client2, response, hrefs[0])
	if err != nil {
		return nil, "", err
	}
	identity := &strictACEvaluationIdentity{matches: map[string]bool{}}
	type item struct {
		path string
	}
	queue := []item{{path: principal}}
	visited := map[string]bool{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		key := strictPrincipalMatchPath(current.path)
		if visited[key] {
			continue
		}
		visited[key] = true
		resource, err := strictPrincipalMatchReadResource(ctx, t, t.Client2, key, "19c.5 identity "+key)
		if err != nil {
			return nil, "", err
		}
		resourceType := strictPrincipalMatchProperty(resource, "resourcetype")
		membership := strictPrincipalMatchProperty(resource, "group-membership")
		if !resource.principal || resourceType.code != http.StatusOK || resource.canonical == "" || membership.code != http.StatusOK {
			return nil, "", strictACEvaluationSkipf("second-user identity %s lacks principal resourcetype, principal-URL, or group-membership", key)
		}
		canonical := strictPrincipalMatchPath(resource.canonical)
		if identity.matches[canonical] {
			continue
		}
		identity.matches[canonical] = true
		if len(identity.matches) > 64 {
			return nil, "", strictACEvaluationSkipf("second-user transitive group closure exceeds 64 principals")
		}
		for _, member := range resource.memberships {
			queue = append(queue, item{path: member})
		}
	}
	if len(identity.matches) == 0 {
		return nil, "", strictACEvaluationSkipf("second-user identity is empty")
	}
	return identity, strictPrincipalMatchPath(principal), nil
}

func strictACEvaluationMembers(ctx context.Context, t *harness.T, path, label string) (map[string]string, error) {
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "1", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusNotFound || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return nil, strictACEvaluationSkipf("%s returned HTTP %d", label, response.Status)
	}
	if response.Status != http.StatusMultiStatus {
		return nil, fmt.Errorf("%s returned HTTP %d, want 207", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, strictACEvaluationFail(t, label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return nil, strictACEvaluationFail(t, label, fmt.Errorf("response root is not DAV:multistatus"))
	}
	members := map[string]string{}
	for _, node := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(node, davNamespace, "href"))
		resolved, err := strictPrincipalSearchResolveResponse(t.Client, response, href)
		if err != nil {
			return nil, strictACEvaluationFail(t, label, err)
		}
		key := strictPrincipalMatchPath(resolved)
		if members[key] != "" {
			return nil, strictACEvaluationFail(t, label, fmt.Errorf("duplicate member %s", key))
		}
		resourceType, _, err := strictACEvaluationRequireProperty(node, davNamespace, "resourcetype", http.StatusOK)
		if err != nil {
			return nil, err
		}
		canonical, err := strictACEvaluationCanonical(resourceType, t.Client, key, false)
		if err != nil {
			return nil, err
		}
		members[key] = canonical
		if len(members) > 64 {
			return nil, strictACEvaluationSkipf("%s exceeds 64 discovered members", label)
		}
	}
	if _, ok := members[strictPrincipalMatchPath(path)]; !ok {
		return nil, strictACEvaluationSkipf("%s omitted its target response", label)
	}
	return members, nil
}

func strictACEvaluationAddCollection(ctx context.Context, t *harness.T, state *strictACEvaluationState, path string) error {
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictACEvaluationAddFile(ctx context.Context, t *harness.T, state *strictACEvaluationState, path string, body []byte) error {
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictACEvaluationTrackDestination(t *harness.T, state *strictACEvaluationState, path string) {
	t.Fixtures.Track(strings.TrimPrefix(path, "/"))
	state.paths = append(state.paths, path)
}

func strictACEvaluationSelectAggregate(resources []*strictACEvaluationResource) (strictACEvaluationKey, []strictACEvaluationKey, error) {
	bind := strictACEvaluationKey{space: davNamespace, local: "bind"}
	unbind := strictACEvaluationKey{space: davNamespace, local: "unbind"}
	blocked := map[strictACEvaluationKey]bool{
		{space: davNamespace, local: "read"}:                            true,
		{space: davNamespace, local: "read-acl"}:                        true,
		{space: davNamespace, local: "read-current-user-privilege-set"}: true,
	}
	for _, candidate := range strictACEvaluationSortedNodeKeys(resources[0].tree.nodes) {
		first := resources[0].tree.nodes[candidate]
		if first.abstract || len(first.children) == 0 || len(first.nonAbstract) < 4 || !first.nonAbstract[bind] || !first.nonAbstract[unbind] || blocked[candidate] {
			continue
		}
		blockedClosure := false
		for key := range first.closure {
			if blocked[key] {
				blockedClosure = true
				break
			}
		}
		if blockedClosure {
			continue
		}
		usable := true
		for _, resource := range resources[1:] {
			entry := resource.tree.nodes[candidate]
			if entry == nil || entry.abstract || len(entry.children) == 0 || !entry.nonAbstract[bind] || !entry.nonAbstract[unbind] || !reflect.DeepEqual(entry.closure, first.closure) || !reflect.DeepEqual(entry.nonAbstract, first.nonAbstract) {
				usable = false
				break
			}
		}
		if usable {
			return candidate, strictACEvaluationSortedKeys(first.nonAbstract), nil
		}
	}
	return strictACEvaluationKey{}, nil, strictACEvaluationSkipf("no common non-abstract aggregate with identical bind/unbind closure and readable privilege reporting was discovered")
}

func strictACEvaluationCheckBaseline(cl *client.Client, state *strictACEvaluationState, resources []*strictACEvaluationResource, currentResources []*strictACEvaluationResource) error {
	selected := state.baseline[state.directSource].tree.nodes[state.aggregate].closure
	for _, resource := range resources {
		if resource.grantOnly {
			return strictACEvaluationSkipf("%s advertises grant-only; ordered deny evaluation is unavailable", resource.path)
		}
		if resource.denyBeforeGrant {
			return strictACEvaluationSkipf("%s advertises deny-before-grant; grant-first evaluation is unavailable", resource.path)
		}
		for _, ace := range resource.aces {
			expanded := strictACEvaluationExpand(ace, resource.tree)
			intersects := false
			for key := range selected {
				if expanded[key] {
					intersects = true
					break
				}
			}
			if !intersects {
				continue
			}
			matched, known, err := strictACEvaluationMatchPrincipal(resource, ace, state.identity, cl)
			if err != nil {
				return err
			}
			if !known {
				return strictACEvaluationSkipf("baseline ACE on %s has an inconclusive principal", resource.path)
			}
			if matched {
				return strictACEvaluationSkipf("baseline ACE on %s already matches the second user for the selected aggregate", resource.path)
			}
		}
	}
	for _, resource := range currentResources {
		expected, err := strictACEvaluationReferenceCurrent(resource, state.identity, cl)
		if err != nil {
			return err
		}
		missing, unexpected := strictACEvaluationDifference(resource.current, expected)
		if len(missing) != 0 || len(unexpected) != 0 {
			return strictACEvaluationSkipf("visible ACL on %s does not explain baseline privileges; missing %v unexpected %v", resource.path, missing, unexpected)
		}
	}
	return nil
}

func strictACEvaluationMakeACE(principal string, grant bool, privileges []strictACEvaluationKey) *strictXMLNode {
	ace := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "ace"}}
	principalNode := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "principal"}}
	principalNode.Children = []*strictXMLNode{{Name: xml.Name{Space: davNamespace, Local: "href"}, Text: principal}}
	ace.Children = append(ace.Children, principalNode)
	clause := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "deny"}}
	if grant {
		clause.Name.Local = "grant"
	}
	for _, privilege := range privileges {
		wrapper := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "privilege"}}
		wrapper.Children = []*strictXMLNode{{Name: xml.Name{Space: privilege.space, Local: privilege.local}}}
		clause.Children = append(clause.Children, wrapper)
	}
	ace.Children = append(ace.Children, clause)
	return ace
}

func strictACEvaluationBaselineNodes(resource *strictACEvaluationResource) []*strictXMLNode {
	var nodes []*strictXMLNode
	for _, ace := range resource.aces {
		if !ace.protected && !ace.inherited {
			nodes = append(nodes, ace.raw)
		}
	}
	return nodes
}

func strictACEvaluationRenderDocument(nodes []*strictXMLNode) ([]byte, error) {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:acl xmlns:D="DAV:">`)
	for _, node := range nodes {
		rendered, err := strictPrivateEventsPublicRenderXML(node)
		if err != nil {
			return nil, err
		}
		body.WriteString(rendered)
	}
	body.WriteString(`</D:acl>`)
	return []byte(body.String()), nil
}

func strictACEvaluationBuildRequest(cl *client.Client, resource *strictACEvaluationResource, principal string, privileges []strictACEvaluationKey, order string) ([]byte, string, string, error) {
	baseline := strictACEvaluationBaselineNodes(resource)
	if order == "baseline" {
		body, err := strictACEvaluationRenderDocument(baseline)
		return body, "", "", err
	}
	grant := strictACEvaluationMakeACE(principal, true, privileges)
	deny := strictACEvaluationMakeACE(principal, false, privileges)
	grantSignature, err := strictACEvaluationCanonical(grant, cl, resource.path, true)
	if err != nil {
		return nil, "", "", err
	}
	denySignature, err := strictACEvaluationCanonical(deny, cl, resource.path, true)
	if err != nil {
		return nil, "", "", err
	}
	nodes := append([]*strictXMLNode(nil), baseline...)
	switch order {
	case "grant-first":
		nodes = append(nodes, grant, deny)
	case "deny-first":
		nodes = append([]*strictXMLNode{deny}, nodes...)
		nodes = append(nodes, grant)
	default:
		return nil, "", "", fmt.Errorf("unknown ACL test order %q", order)
	}
	body, err := strictACEvaluationRenderDocument(nodes)
	return body, grantSignature, denySignature, err
}

func strictACEvaluationSendACL(ctx context.Context, t *harness.T, path string, body []byte, label string) (bool, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(path, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusOK || response.Status == http.StatusNoContent {
		return true, nil
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return false, nil
	}
	return false, strictACEvaluationFail(t, label, fmt.Errorf("returned HTTP %d, want 200/204 or a refused 403/409/405/501", response.Status))
}

func strictACEvaluationReadDirect(ctx context.Context, t *harness.T, state *strictACEvaluationState, label string) (*strictACEvaluationResource, *strictACEvaluationResource, error) {
	source, err := strictACEvaluationReadResource(ctx, t, state.directSource, label+" source")
	if err != nil {
		return nil, nil, err
	}
	target, err := strictACEvaluationReadResource(ctx, t, state.directTarget, label+" target")
	if err != nil {
		return nil, nil, err
	}
	return source, target, nil
}

func strictACEvaluationReadInherited(ctx context.Context, t *harness.T, state *strictACEvaluationState, label string) (*strictACEvaluationResource, *strictACEvaluationResource, *strictACEvaluationResource, error) {
	root, err := strictACEvaluationReadResource(ctx, t, state.inheritedRoot, label+" root")
	if err != nil {
		return nil, nil, nil, err
	}
	source, err := strictACEvaluationReadResource(ctx, t, state.inheritedSource, label+" source")
	if err != nil {
		return nil, nil, nil, err
	}
	target, err := strictACEvaluationReadResource(ctx, t, state.inheritedTarget, label+" target")
	if err != nil {
		return nil, nil, nil, err
	}
	return root, source, target, nil
}

func strictACEvaluationCanonicals(aces []strictACEvaluationACE) []string {
	values := make([]string, 0, len(aces))
	for _, ace := range aces {
		values = append(values, ace.canonical)
	}
	return values
}

func strictACEvaluationVerifyTestACE(t *harness.T, before, after *strictACEvaluationResource, grantSignature, denySignature, order, inheritedFrom, label string, inheritedChild bool) error {
	grantIndex, denyIndex := -1, -1
	grantCount, denyCount := 0, 0
	remaining := []string{}
	for index, ace := range after.aces {
		switch ace.signature {
		case grantSignature:
			grantIndex = index
			grantCount++
		case denySignature:
			denyIndex = index
			denyCount++
		default:
			remaining = append(remaining, ace.canonical)
		}
	}
	if grantCount != 1 || denyCount != 1 {
		if inheritedChild && (grantCount == 0 || denyCount == 0) {
			return strictACEvaluationSkipf("%s did not dynamically inherit both test ACEs", label)
		}
		return strictACEvaluationFail(t, label, fmt.Errorf("test ACE counts grant=%d deny=%d, want one each", grantCount, denyCount))
	}
	for _, indexed := range []struct {
		index int
		ace   strictACEvaluationACE
	}{{grantIndex, after.aces[grantIndex]}, {denyIndex, after.aces[denyIndex]}} {
		ace := indexed.ace
		if inheritedFrom == "" {
			if ace.inherited || ace.protected {
				return strictACEvaluationFail(t, label, fmt.Errorf("direct test ACE gained protected/inherited markers"))
			}
			continue
		}
		if !ace.inherited {
			if inheritedChild {
				return strictACEvaluationSkipf("%s copied a test ACE without DAV:inherited; dynamic inheritance is unconfirmed", label)
			}
			return strictACEvaluationFail(t, label, fmt.Errorf("source test ACE is not direct"))
		}
		if ace.protected || ace.inheritedHref != strictPrincipalMatchPath(inheritedFrom) {
			return strictACEvaluationFail(t, label, fmt.Errorf("inherited test ACE href = %q, want %q", ace.inheritedHref, inheritedFrom))
		}
	}
	if order == "grant-first" && grantIndex > denyIndex || order == "deny-first" && denyIndex > grantIndex {
		return strictACEvaluationFail(t, label, fmt.Errorf("test ACE order grant=%d deny=%d, want %s", grantIndex, denyIndex, order))
	}
	if !reflect.DeepEqual(remaining, strictACEvaluationCanonicals(before.aces)) {
		return strictACEvaluationFail(t, label, fmt.Errorf("baseline ACE sequence changed beyond the two test ACEs"))
	}
	return nil
}

func strictACEvaluationVerifyBaselineResource(t *harness.T, before, after *strictACEvaluationResource, label string) error {
	if !reflect.DeepEqual(before.tree, after.tree) || !reflect.DeepEqual(strictACEvaluationCanonicals(before.aces), strictACEvaluationCanonicals(after.aces)) || before.grantOnly != after.grantOnly || before.denyBeforeGrant != after.denyBeforeGrant || !reflect.DeepEqual(before.owner, after.owner) || !reflect.DeepEqual(before.group, after.group) || !reflect.DeepEqual(before.inheritedACLSet, after.inheritedACLSet) {
		return strictACEvaluationFail(t, label, fmt.Errorf("original ACL, supported privileges, restrictions, or ownership baseline differs"))
	}
	return nil
}

func strictACEvaluationVerifyBaselineCurrentResource(ctx context.Context, t *harness.T, before *strictACEvaluationResource, path, label string) error {
	after, err := strictACEvaluationReadResource(ctx, t, path, label)
	if err != nil {
		return err
	}
	if err := strictACEvaluationVerifyBaselineResource(t, before, after, label); err != nil {
		return err
	}
	if err := strictACEvaluationReadCurrent(ctx, t, after, label+" current"); err != nil {
		return err
	}
	if !reflect.DeepEqual(before.current, after.current) {
		return strictACEvaluationFail(t, label, fmt.Errorf("original current-user privileges differ"))
	}
	return nil
}

func strictACEvaluationVerifyBaselineState(ctx context.Context, t *harness.T, state *strictACEvaluationState, inherited bool, label string) error {
	if inherited {
		root, source, target, err := strictACEvaluationReadInherited(ctx, t, state, label)
		if err != nil {
			return err
		}
		for _, pair := range []struct {
			before *strictACEvaluationResource
			after  *strictACEvaluationResource
			name   string
		}{{state.baseline[state.inheritedRoot], root, "root"}, {state.baseline[state.inheritedSource], source, "source"}, {state.baseline[state.inheritedTarget], target, "target"}} {
			if err := strictACEvaluationVerifyBaselineResource(t, pair.before, pair.after, label+" "+pair.name); err != nil {
				return err
			}
		}
		for _, pair := range []struct {
			before *strictACEvaluationResource
			after  *strictACEvaluationResource
			name   string
		}{{state.baseline[state.inheritedSource], source, "source"}, {state.baseline[state.inheritedTarget], target, "target"}} {
			if err := strictACEvaluationReadCurrent(ctx, t, pair.after, label+" "+pair.name+" current"); err != nil {
				return err
			}
			if !reflect.DeepEqual(pair.before.current, pair.after.current) {
				return strictACEvaluationFail(t, label+" "+pair.name, fmt.Errorf("original current-user privileges differ"))
			}
		}
		return nil
	}
	source, target, err := strictACEvaluationReadDirect(ctx, t, state, label)
	if err != nil {
		return err
	}
	for _, pair := range []struct {
		before *strictACEvaluationResource
		after  *strictACEvaluationResource
		name   string
	}{{state.baseline[state.directSource], source, "source"}, {state.baseline[state.directTarget], target, "target"}} {
		if err := strictACEvaluationVerifyBaselineResource(t, pair.before, pair.after, label+" "+pair.name); err != nil {
			return err
		}
		if err := strictACEvaluationReadCurrent(ctx, t, pair.after, label+" "+pair.name+" current"); err != nil {
			return err
		}
		if !reflect.DeepEqual(pair.before.current, pair.after.current) {
			return strictACEvaluationFail(t, label+" "+pair.name, fmt.Errorf("original current-user privileges differ"))
		}
	}
	return nil
}

func strictACEvaluationReset(ctx context.Context, t *harness.T, state *strictACEvaluationState, inherited bool, label string) error {
	if inherited {
		baseline := state.baseline[state.inheritedRoot]
		body, _, _, err := strictACEvaluationBuildRequest(t.Client, baseline, state.principal, nil, "baseline")
		if err != nil {
			return err
		}
		accepted, err := strictACEvaluationSendACL(ctx, t, state.inheritedRoot, body, label+" root reset")
		if err != nil {
			return err
		}
		if !accepted {
			return strictACEvaluationFail(t, label, fmt.Errorf("baseline ACL restoration was refused"))
		}
		return strictACEvaluationVerifyBaselineState(ctx, t, state, true, label+" verified")
	}
	for _, path := range []string{state.directSource, state.directTarget} {
		baseline := state.baseline[path]
		body, _, _, err := strictACEvaluationBuildRequest(t.Client, baseline, state.principal, nil, "baseline")
		if err != nil {
			return err
		}
		accepted, err := strictACEvaluationSendACL(ctx, t, path, body, label+" "+path+" reset")
		if err != nil {
			return err
		}
		if !accepted {
			return strictACEvaluationFail(t, label, fmt.Errorf("baseline ACL restoration was refused on %s", path))
		}
	}
	return strictACEvaluationVerifyBaselineState(ctx, t, state, false, label+" verified")
}

func strictACEvaluationApplyDirect(ctx context.Context, t *harness.T, state *strictACEvaluationState, profile strictACEvaluationProfile, privileges []strictACEvaluationKey) (*strictACEvaluationResource, *strictACEvaluationResource, error) {
	for _, item := range []struct {
		path  string
		order string
	}{{state.directSource, profile.sourceOrder}, {state.directTarget, profile.targetOrder}} {
		baseline := state.baseline[item.path]
		body, grantSignature, denySignature, err := strictACEvaluationBuildRequest(t.Client, baseline, state.principal, privileges, item.order)
		if err != nil {
			return nil, nil, err
		}
		accepted, err := strictACEvaluationSendACL(ctx, t, item.path, body, profile.name+" "+item.path)
		if err != nil {
			return nil, nil, err
		}
		if !accepted {
			if item.path == state.directTarget {
				if verifyErr := strictACEvaluationVerifyBaselineCurrentResource(ctx, t, baseline, item.path, profile.name+" refused-target"); verifyErr != nil {
					return nil, nil, verifyErr
				}
				if resetErr := strictACEvaluationReset(ctx, t, state, false, profile.name+" refused-target reset"); resetErr != nil {
					return nil, nil, resetErr
				}
			} else if verifyErr := strictACEvaluationVerifyBaselineState(ctx, t, state, false, profile.name+" refused-source"); verifyErr != nil {
				return nil, nil, verifyErr
			}
			return nil, nil, strictACEvaluationSkipf("%s ACL request on %s was refused without mutation", profile.name, item.path)
		}
		after, err := strictACEvaluationReadResource(ctx, t, item.path, profile.name+" read-back "+item.path)
		if err != nil {
			return nil, nil, err
		}
		if err := strictACEvaluationVerifyTestACE(t, baseline, after, grantSignature, denySignature, item.order, "", profile.name+" "+item.path, false); err != nil {
			return nil, nil, err
		}
	}
	return strictACEvaluationReadDirect(ctx, t, state, profile.name+" effective")
}

func strictACEvaluationApplyInherited(ctx context.Context, t *harness.T, state *strictACEvaluationState, profile strictACEvaluationProfile, privileges []strictACEvaluationKey) (*strictACEvaluationResource, *strictACEvaluationResource, *strictACEvaluationResource, error) {
	baseline := state.baseline[state.inheritedRoot]
	body, grantSignature, denySignature, err := strictACEvaluationBuildRequest(t.Client, baseline, state.principal, privileges, profile.sourceOrder)
	if err != nil {
		return nil, nil, nil, err
	}
	accepted, err := strictACEvaluationSendACL(ctx, t, state.inheritedRoot, body, profile.name+" inherited root")
	if err != nil {
		return nil, nil, nil, err
	}
	if !accepted {
		if verifyErr := strictACEvaluationVerifyBaselineState(ctx, t, state, true, profile.name+" refused"); verifyErr != nil {
			return nil, nil, nil, verifyErr
		}
		return nil, nil, nil, strictACEvaluationSkipf("%s inherited ACL request was refused without mutation", profile.name)
	}
	root, source, target, err := strictACEvaluationReadInherited(ctx, t, state, profile.name+" inherited effective")
	if err != nil {
		return nil, nil, nil, err
	}
	if err := strictACEvaluationVerifyTestACE(t, baseline, root, grantSignature, denySignature, profile.sourceOrder, "", profile.name+" root", false); err != nil {
		return nil, nil, nil, err
	}
	for _, pair := range []struct {
		before *strictACEvaluationResource
		after  *strictACEvaluationResource
		name   string
	}{{state.baseline[state.inheritedSource], source, "source"}, {state.baseline[state.inheritedTarget], target, "target"}} {
		if err := strictACEvaluationVerifyTestACE(t, pair.before, pair.after, grantSignature, denySignature, profile.sourceOrder, state.inheritedRoot, profile.name+" inherited "+pair.name, true); err != nil {
			return nil, nil, nil, err
		}
	}
	return root, source, target, nil
}

func strictACEvaluationExpectGET(ctx context.Context, t *harness.T, path string, body []byte, present bool, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if !present {
		if response.Status != http.StatusNotFound {
			return strictACEvaluationFail(t, label, fmt.Errorf("GET returned HTTP %d, want 404", response.Status))
		}
		return nil
	}
	if response.Status != http.StatusOK || !reflect.DeepEqual(response.Body, body) {
		return strictACEvaluationFail(t, label, fmt.Errorf("GET returned HTTP %d body %q, want 200 body %q", response.Status, response.Body, body))
	}
	return nil
}

func strictACEvaluationVerifySentinel(ctx context.Context, t *harness.T, state *strictACEvaluationState, label string) error {
	if err := strictACEvaluationExpectGET(ctx, t, state.sentinel, state.sentinelBody, true, label+" sentinel GET"); err != nil {
		return err
	}
	after, err := strictACEvaluationReadResource(ctx, t, state.sentinel, label+" sentinel ACL")
	if err != nil {
		return err
	}
	return strictACEvaluationVerifyBaselineResource(t, state.sentinelResource, after, label+" sentinel")
}

func strictACEvaluationMove(ctx context.Context, t *harness.T, state *strictACEvaluationState, source, destination string, body []byte, allow bool, label string) error {
	root, err := url.Parse(t.Client2.Root())
	if err != nil {
		return err
	}
	destinationURL := root.ResolveReference(&url.URL{Path: destination})
	resolvedDestination, err := strictSharingResolvePath(t.Client2, "/", destinationURL.String())
	if err != nil {
		return err
	}
	if strictPrincipalMatchPath(resolvedDestination) != strictPrincipalMatchPath(destination) {
		return strictACEvaluationFail(t, label, fmt.Errorf("destination resolution changed %s to %s", destination, resolvedDestination))
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: "MOVE", Path: source, Headers: map[string]string{"Destination": destinationURL.String(), "Overwrite": "F", "Depth": "infinity"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if allow {
		if response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
			return strictACEvaluationFail(t, label, fmt.Errorf("completed-grant MOVE returned HTTP %d, want 201/204", response.Status))
		}
	} else {
		if response.Status != http.StatusForbidden && response.Status != http.StatusNotFound {
			return strictACEvaluationFail(t, label, fmt.Errorf("leading-deny MOVE returned HTTP %d, want 403/404", response.Status))
		}
		if !strictExpectNeedPrivileges(t, label+" denial", response) {
			return fmt.Errorf("leading-deny MOVE error shape differs")
		}
	}
	if allow {
		if err := strictACEvaluationExpectGET(ctx, t, source, nil, false, label+" moved source"); err != nil {
			return err
		}
		return strictACEvaluationExpectGET(ctx, t, destination, body, true, label+" moved destination")
	}
	if err := strictACEvaluationExpectGET(ctx, t, source, body, true, label+" denied source"); err != nil {
		return err
	}
	return strictACEvaluationExpectGET(ctx, t, destination, nil, false, label+" denied destination")
}

func strictACEvaluationVerifyMembers(t *harness.T, before, after map[string]string, source, destination, sourceCanonical string, allow bool, sourceSide bool, label string) error {
	expected := map[string]string{}
	for key, value := range before {
		expected[key] = value
	}
	sourceKey := strictPrincipalMatchPath(source)
	destinationKey := strictPrincipalMatchPath(destination)
	if allow {
		if sourceSide {
			delete(expected, sourceKey)
		} else {
			expected[destinationKey] = sourceCanonical
		}
	}
	if !reflect.DeepEqual(expected, after) {
		return strictACEvaluationFail(t, label, fmt.Errorf("membership differs after MOVE; allow=%v sourceSide=%v", allow, sourceSide))
	}
	return nil
}

func strictACEvaluationRunProfile(ctx context.Context, t *harness.T, state *strictACEvaluationState, profile strictACEvaluationProfile) error {
	name := t.Fixtures.Path("acl-evaluation-" + profile.name)
	sourceParent := state.directSource
	targetParent := state.directTarget
	if profile.inherited {
		sourceParent = state.inheritedSource
		targetParent = state.inheritedTarget
	}
	source := strictACEvaluationChild(sourceParent, name+"-source.txt")
	destination := strictACEvaluationChild(targetParent, name+"-destination.txt")
	body := []byte("source-" + name)
	if err := strictACEvaluationAddFile(ctx, t, state, source, body); err != nil {
		return err
	}
	strictACEvaluationTrackDestination(t, state, destination)
	privileges := []strictACEvaluationKey{state.aggregate}
	if profile.expanded {
		privileges = state.expanded
	}
	var sourceResource, targetResource *strictACEvaluationResource
	var inheritedRootResource *strictACEvaluationResource
	var err error
	if profile.inherited {
		inheritedRootResource, sourceResource, targetResource, err = strictACEvaluationApplyInherited(ctx, t, state, profile, privileges)
	} else {
		sourceResource, targetResource, err = strictACEvaluationApplyDirect(ctx, t, state, profile, privileges)
	}
	if err != nil {
		if profile.optional && strictACEvaluationIsSkip(err) {
			t.Notef("19c.5 reduced coverage: %v", err)
			return nil
		}
		return err
	}
	unbind := strictACEvaluationKey{space: davNamespace, local: "unbind"}
	bind := strictACEvaluationKey{space: davNamespace, local: "bind"}
	sourceAllowed, err := strictACEvaluationEvaluate(sourceResource, state.identity, t.Client2, map[strictACEvaluationKey]bool{unbind: true})
	if err != nil {
		return err
	}
	targetAllowed, err := strictACEvaluationEvaluate(targetResource, state.identity, t.Client2, map[strictACEvaluationKey]bool{bind: true})
	if err != nil {
		return err
	}
	allow := sourceAllowed && targetAllowed
	wantAllow := profile.sourceOrder == "grant-first" && profile.targetOrder == "grant-first"
	if allow != wantAllow {
		return strictACEvaluationFail(t, profile.name, fmt.Errorf("ordered effective ACL produced operational allow=%v, want %v", allow, wantAllow))
	}
	sourceExpected, err := strictACEvaluationReferenceCurrent(sourceResource, state.identity, t.Client2)
	if err != nil {
		return err
	}
	targetExpected, err := strictACEvaluationReferenceCurrent(targetResource, state.identity, t.Client2)
	if err != nil {
		return err
	}
	if profile.name == "direct-grant" {
		state.grantCurrent = map[string]map[strictACEvaluationKey]bool{state.directSource: sourceExpected, state.directTarget: targetExpected}
	}
	if profile.name == "direct-expanded" {
		if !reflect.DeepEqual(state.grantCurrent[state.directSource], sourceExpected) || !reflect.DeepEqual(state.grantCurrent[state.directTarget], targetExpected) {
			return strictACEvaluationFail(t, profile.name, fmt.Errorf("aggregate and expanded privilege grants produced different effective sets"))
		}
	}
	sourceBefore, err := strictACEvaluationMembers(ctx, t, sourceParent, profile.name+" source members before")
	if err != nil {
		return err
	}
	targetBefore, err := strictACEvaluationMembers(ctx, t, targetParent, profile.name+" target members before")
	if err != nil {
		return err
	}
	sourceKey := strictPrincipalMatchPath(source)
	destinationKey := strictPrincipalMatchPath(destination)
	sourceCanonical := sourceBefore[sourceKey]
	if sourceCanonical == "" || targetBefore[destinationKey] != "" {
		return strictACEvaluationFail(t, profile.name, fmt.Errorf("MOVE fixture preflight source presence or destination absence differs"))
	}
	if err := strictACEvaluationVerifySentinel(ctx, t, state, profile.name+" before"); err != nil {
		return err
	}
	if err := strictACEvaluationMove(ctx, t, state, source, destination, body, allow, profile.name+" MOVE"); err != nil {
		return err
	}
	sourceAfter, err := strictACEvaluationMembers(ctx, t, sourceParent, profile.name+" source members after")
	if err != nil {
		return err
	}
	targetAfter, err := strictACEvaluationMembers(ctx, t, targetParent, profile.name+" target members after")
	if err != nil {
		return err
	}
	if err := strictACEvaluationVerifyMembers(t, sourceBefore, sourceAfter, source, destination, sourceCanonical, allow, true, profile.name+" source membership"); err != nil {
		return err
	}
	if err := strictACEvaluationVerifyMembers(t, targetBefore, targetAfter, source, destination, sourceCanonical, allow, false, profile.name+" target membership"); err != nil {
		return err
	}
	if err := strictACEvaluationVerifySentinel(ctx, t, state, profile.name+" after"); err != nil {
		return err
	}
	var postSource, postTarget *strictACEvaluationResource
	var postInheritedRoot *strictACEvaluationResource
	if profile.inherited {
		postInheritedRoot, postSource, postTarget, err = strictACEvaluationReadInherited(ctx, t, state, profile.name+" post-MOVE")
	} else {
		postSource, postTarget, err = strictACEvaluationReadDirect(ctx, t, state, profile.name+" post-MOVE")
	}
	if err != nil {
		return err
	}
	if profile.inherited {
		if err := strictACEvaluationVerifyBaselineResource(t, inheritedRootResource, postInheritedRoot, profile.name+" post-MOVE inherited root ACL"); err != nil {
			return err
		}
	}
	if err := strictACEvaluationVerifyBaselineResource(t, sourceResource, postSource, profile.name+" post-MOVE source ACL"); err != nil {
		return err
	}
	if err := strictACEvaluationVerifyBaselineResource(t, targetResource, postTarget, profile.name+" post-MOVE target ACL"); err != nil {
		return err
	}
	if err := strictACEvaluationReadCurrent(ctx, t, postSource, profile.name+" post-MOVE source current"); err != nil {
		return err
	}
	if err := strictACEvaluationReadCurrent(ctx, t, postTarget, profile.name+" post-MOVE target current"); err != nil {
		return err
	}
	for _, pair := range []struct {
		actual   map[strictACEvaluationKey]bool
		expected map[strictACEvaluationKey]bool
		name     string
	}{{postSource.current, sourceExpected, "source"}, {postTarget.current, targetExpected, "target"}} {
		missing, unexpected := strictACEvaluationDifference(pair.actual, pair.expected)
		if len(missing) != 0 || len(unexpected) != 0 {
			return strictACEvaluationFail(t, profile.name+" "+pair.name, fmt.Errorf("effective privilege set differs: missing %v unexpected %v", missing, unexpected))
		}
	}
	if err := strictACEvaluationReset(ctx, t, state, profile.inherited, profile.name+" reset"); err != nil {
		return err
	}
	t.Notef("19c.5 %s completed with operational allow=%v and exact ordered effective privileges", profile.name, allow)
	return nil
}

func strictACEvaluationNewState(ctx context.Context, t *harness.T) (*strictACEvaluationState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.5 original home membership")
	if err != nil {
		return nil, err
	}
	return &strictACEvaluationState{home: home, homeBaseline: baseline, baseline: map[string]*strictACEvaluationResource{}}, nil
}

func strictACEvaluationSetup(ctx context.Context, t *harness.T, state *strictACEvaluationState) error {
	state.sentinel = strictACEvaluationChild(state.home, t.Fixtures.Path("acl-evaluation-sentinel")+".txt")
	state.sentinelBody = []byte("sentinel-" + t.Fixtures.Path("acl-evaluation-sentinel"))
	if err := strictACEvaluationAddFile(ctx, t, state, state.sentinel, state.sentinelBody); err != nil {
		return err
	}
	var err error
	state.sentinelResource, err = strictACEvaluationReadResource(ctx, t, state.sentinel, "19c.5 sentinel baseline")
	if err != nil {
		return err
	}
	state.inheritedRoot = strictACEvaluationChild(state.home, t.Fixtures.Path("acl-evaluation-inherited-root"))
	state.inheritedSource = strictACEvaluationChild(state.inheritedRoot, t.Fixtures.Path("acl-evaluation-inherited-source"))
	state.inheritedTarget = strictACEvaluationChild(state.inheritedRoot, t.Fixtures.Path("acl-evaluation-inherited-target"))
	directRoot := strictACEvaluationChild(state.home, t.Fixtures.Path("acl-evaluation-direct-root"))
	state.directSource = strictACEvaluationChild(directRoot, t.Fixtures.Path("acl-evaluation-direct-source"))
	state.directTarget = strictACEvaluationChild(directRoot, t.Fixtures.Path("acl-evaluation-direct-target"))
	for _, path := range []string{directRoot, state.directSource, state.directTarget, state.inheritedRoot, state.inheritedSource, state.inheritedTarget} {
		if err := strictACEvaluationAddCollection(ctx, t, state, path); err != nil {
			return err
		}
	}
	for _, path := range []string{state.directSource, state.directTarget, state.inheritedRoot, state.inheritedSource, state.inheritedTarget} {
		resource, err := strictACEvaluationReadResource(ctx, t, path, "19c.5 baseline "+path)
		if err != nil {
			return err
		}
		state.baseline[path] = resource
	}
	currentResources := []*strictACEvaluationResource{state.baseline[state.directSource], state.baseline[state.directTarget], state.baseline[state.inheritedSource], state.baseline[state.inheritedTarget]}
	for _, resource := range currentResources {
		if err := strictACEvaluationReadCurrent(ctx, t, resource, "19c.5 baseline current "+resource.path); err != nil {
			return err
		}
	}
	resources := []*strictACEvaluationResource{state.baseline[state.directSource], state.baseline[state.directTarget], state.baseline[state.inheritedRoot], state.baseline[state.inheritedSource], state.baseline[state.inheritedTarget]}
	aggregate, expanded, err := strictACEvaluationSelectAggregate(resources)
	if err != nil {
		return err
	}
	state.aggregate = aggregate
	state.expanded = expanded
	if err := strictACEvaluationCheckBaseline(t.Client2, state, resources, currentResources); err != nil {
		return err
	}
	t.Notef("19c.5 discovered aggregate {%s} with %d non-abstract expanded privileges and exact readable baselines", strictACEvaluationKeyString(aggregate), len(expanded))
	return nil
}

func strictACEvaluationCleanup(ctx context.Context, t *harness.T, state *strictACEvaluationState, label string) error {
	state.cleanupAttempted = true
	var first error
	for index := len(state.paths) - 1; index >= 0; index-- {
		path := state.paths[index]
		if err := strictSharingDeleteVerified(ctx, t.Client, path, label+" "+path); err != nil && first == nil {
			first = err
		}
	}
	members, err := strictACEvaluationMembers(ctx, t, state.home, label+" final home")
	if err != nil {
		if first == nil {
			first = err
		}
	} else if !reflect.DeepEqual(members, state.homeBaseline) && first == nil {
		first = strictACEvaluationFail(t, label, fmt.Errorf("original home membership differs after cleanup"))
	}
	if first != nil {
		return first
	}
	state.cleaned = true
	return nil
}

func strictACEvaluationRunCase(ctx context.Context, t *harness.T) (result error) {
	if t.Client2 == nil {
		return harness.NotApplicablef("19c.5 second user is unavailable")
	}
	identity, principal, err := strictACEvaluationSecondIdentity(ctx, t)
	if err != nil {
		return strictACEvaluationSetupError(err)
	}
	state, err := strictACEvaluationNewState(ctx, t)
	if err != nil {
		return strictACEvaluationSetupError(err)
	}
	state.identity = identity
	state.principal = principal
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.5 %v", result)
		}
	}()
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictACEvaluationCleanup(cleanupCtx, t, state, "19c.5 deferred cleanup"); err != nil {
			t.Errorf("19c.5 deferred cleanup: %v", err)
		}
	}()
	if err := strictACEvaluationSetup(ctx, t, state); err != nil {
		return err
	}
	profiles := []strictACEvaluationProfile{
		{name: "direct-grant", sourceOrder: "grant-first", targetOrder: "grant-first"},
		{name: "direct-deny", sourceOrder: "deny-first", targetOrder: "deny-first"},
		{name: "direct-expanded", sourceOrder: "grant-first", targetOrder: "grant-first", expanded: true, optional: true},
		{name: "direct-mixed", sourceOrder: "grant-first", targetOrder: "deny-first", optional: true},
		{name: "inherited-grant", inherited: true, sourceOrder: "grant-first", targetOrder: "grant-first"},
		{name: "inherited-deny", inherited: true, sourceOrder: "deny-first", targetOrder: "deny-first"},
	}
	for _, profile := range profiles {
		if err := strictACEvaluationRunProfile(ctx, t, state, profile); err != nil {
			return err
		}
	}
	if err := strictACEvaluationVerifySentinel(ctx, t, state, "19c.5 final"); err != nil {
		return err
	}
	if err := strictACEvaluationCleanup(ctx, t, state, "19c.5 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.5 ordered direct/inherited profiles, exact effective privileges, and original baseline restoration completed")
	return nil
}
