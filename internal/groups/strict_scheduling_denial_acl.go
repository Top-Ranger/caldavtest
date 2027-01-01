package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictSchedulingDenialEndpoint struct {
	client    *client.Client
	principal string
	home      string
	inbox     string
	outbox    string
	address   string
	identity  *strictACEvaluationIdentity
}

func strictSchedulingDenialIdentity(ctx context.Context, t *harness.T, cl *client.Client, label string) (*strictACEvaluationIdentity, string, error) {
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: "/", Body: dav.PropfindBody(false, "<D:current-user-principal/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, "", err
	}
	target, err := strictSchedulingDenialResponse(t, cl, response, "/", label+" current principal")
	if err != nil {
		return nil, "", err
	}
	property, _, err := strictACEvaluationRequireProperty(target, davNamespace, "current-user-principal", http.StatusOK)
	if err != nil {
		return nil, "", err
	}
	hrefs := strictXMLHrefs(property)
	if len(hrefs) != 1 || len(property.Children) != 1 || strings.TrimSpace(hrefs[0]) == "" {
		return nil, "", fmt.Errorf("%s current-user-principal requires one nonempty href", label)
	}
	principal, err := strictPrincipalSearchResolveResponse(cl, response, hrefs[0])
	if err != nil {
		return nil, "", err
	}
	identity := &strictACEvaluationIdentity{matches: map[string]bool{}}
	queue := []string{principal}
	visited := map[string]bool{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		key := strictPrincipalMatchPath(current)
		if visited[key] {
			continue
		}
		visited[key] = true
		resource, err := strictPrincipalMatchReadResource(ctx, t, cl, key, label+" identity "+key)
		if err != nil {
			return nil, "", err
		}
		resourceType := strictPrincipalMatchProperty(resource, "resourcetype")
		membership := strictPrincipalMatchProperty(resource, "group-membership")
		if !resource.principal || resourceType.code != http.StatusOK || resource.canonical == "" || membership.code != http.StatusOK {
			return nil, "", strictACEvaluationSkipf("%s identity %s lacks principal resourcetype, principal-URL, or group-membership", label, key)
		}
		canonical := strictPrincipalMatchPath(resource.canonical)
		if identity.matches[canonical] {
			continue
		}
		identity.matches[canonical] = true
		if len(identity.matches) > 64 {
			return nil, "", strictACEvaluationSkipf("%s transitive group closure exceeds 64 principals", label)
		}
		queue = append(queue, resource.memberships...)
	}
	if len(identity.matches) == 0 {
		return nil, "", strictACEvaluationSkipf("%s identity is empty", label)
	}
	return identity, strictPrincipalMatchPath(principal), nil
}

func strictSchedulingDenialDiscover(ctx context.Context, t *harness.T, cl *client.Client, label string) (*strictSchedulingDenialEndpoint, string, error) {
	identity, principal, err := strictSchedulingDenialIdentity(ctx, t, cl, label)
	if err != nil {
		return nil, "", err
	}
	principalResponse, root, err := strictEntryPointPropfind(ctx, cl, principal, "0",
		`<C:calendar-user-address-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
		`<C:calendar-home-set xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
		`<C:schedule-inbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`,
		`<C:schedule-outbox-URL xmlns:C="urn:ietf:params:xml:ns:caldav"/>`)
	if err != nil {
		return nil, "", err
	}
	response, err := strictEntryPointSingleResponse(root, principal)
	if err != nil {
		return nil, "", err
	}
	endpoint := &strictSchedulingDenialEndpoint{client: cl, principal: principal, identity: identity}
	addressProperty := strictXMLProperty(response, caldavNamespace, "calendar-user-address-set", http.StatusOK)
	if addressProperty == nil {
		return nil, "", strictACEvaluationSkipf("%s principal lacks calendar-user-address-set", label)
	}
	addresses := strictXMLHrefs(addressProperty)
	if len(addresses) == 0 || strings.TrimSpace(addresses[0]) == "" {
		return nil, "", strictACEvaluationSkipf("%s principal has an empty calendar-user-address-set", label)
	}
	endpoint.address = strings.TrimSpace(addresses[0])
	for _, item := range []struct {
		local string
		dest  *string
	}{{"calendar-home-set", &endpoint.home}, {"schedule-inbox-URL", &endpoint.inbox}, {"schedule-outbox-URL", &endpoint.outbox}} {
		property := strictXMLProperty(response, caldavNamespace, item.local, http.StatusOK)
		if property == nil {
			return nil, "", strictACEvaluationSkipf("%s principal lacks %s", label, item.local)
		}
		hrefs := strictXMLChildren(property, davNamespace, "href")
		if len(hrefs) == 0 {
			return nil, "", strictACEvaluationSkipf("%s principal has an empty %s", label, item.local)
		}
		value, err := strictEntryPointResponseHref(cl, principalResponse, hrefs[0])
		if err != nil {
			return nil, "", err
		}
		*item.dest = value
	}
	return endpoint, endpoint.address, nil
}

func strictSchedulingDenialReadResourceMode(ctx context.Context, t *harness.T, cl *client.Client, path, label string, requireDescriptions, allowEmptyClauses bool) (*strictACEvaluationResource, error) {
	body := dav.PropfindBody(false,
		"<D:supported-privilege-set/>", "<D:acl/>", "<D:acl-restrictions/>",
		"<D:owner/>", "<D:group/>", "<D:resourcetype/>", "<D:inherited-acl-set/>")
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(path), Body: body, Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	target, err := strictSchedulingDenialResponse(t, cl, response, path, label)
	if err != nil {
		return nil, err
	}
	resource := &strictACEvaluationResource{path: strictPrincipalMatchPath(path)}
	supported, _, err := strictACEvaluationRequireProperty(target, davNamespace, "supported-privilege-set", http.StatusOK)
	if err != nil {
		return nil, err
	}
	resource.tree, err = strictACEvaluationParseTreeMode(supported, requireDescriptions)
	if err != nil {
		return nil, strictACEvaluationFail(t, label+" supported-privilege-set", err)
	}
	acl, _, err := strictACEvaluationRequireProperty(target, davNamespace, "acl", http.StatusOK)
	if err != nil {
		return nil, err
	}
	resource.acl = acl
	resource.aces, err = strictACEvaluationParseACLMode(acl, cl, path, resource.tree, allowEmptyClauses)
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
			resolved, err := strictPrincipalSearchResolveResource(cl, path, href)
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

func strictSchedulingDenialReadResource(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (*strictACEvaluationResource, error) {
	return strictSchedulingDenialReadResourceMode(ctx, t, cl, path, label, true, false)
}

func strictSchedulingDenialReadCurrent(ctx context.Context, t *harness.T, cl *client.Client, resource *strictACEvaluationResource, label string) error {
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(resource.path), Body: dav.PropfindBody(false, "<D:current-user-privilege-set/>"), Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	target, err := strictSchedulingDenialResponse(t, cl, response, resource.path, label)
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

func strictSchedulingDenialAll() map[strictACEvaluationKey]bool {
	values := map[strictACEvaluationKey]bool{}
	for _, collection := range []string{"inbox", "outbox"} {
		for _, key := range strictSchedulingDenialApplicable(collection) {
			values[key] = true
		}
	}
	return values
}

func strictSchedulingDenialStandard(tree *strictACEvaluationTree) []strictACEvaluationKey {
	var values []strictACEvaluationKey
	for _, local := range []string{"read", "read-current-user-privilege-set"} {
		key := strictSchedulingDenialDAVKey(local)
		if entry := tree.nodes[key]; entry != nil && !entry.abstract {
			values = append(values, key)
		}
	}
	return values
}

func strictSchedulingDenialSendACL(ctx context.Context, t *harness.T, cl *client.Client, path string, body []byte, label string) (bool, error) {
	response, err := cl.Do(ctx, client.Request{Method: "ACL", Path: strictDefaultCalendarRequestPath(path), Body: body, Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusOK || response.Status == http.StatusNoContent {
		return true, nil
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return false, nil
	}
	return false, fmt.Errorf("%s returned HTTP %d, want 200/204 or a refused 403/409/405/501", label, response.Status)
}

type strictSchedulingDenialACL struct {
	owner            *strictSchedulingDenialEndpoint
	grantee          *strictSchedulingDenialEndpoint
	path             string
	filterScheduling bool
	baseline         *strictACEvaluationResource
	baselineCurrent  map[strictACEvaluationKey]bool
	current          map[strictACEvaluationKey]bool
	active           bool
}

func strictSchedulingDenialNewACL(ctx context.Context, t *harness.T, owner, grantee *strictSchedulingDenialEndpoint, path string, filterScheduling bool, label string) (*strictSchedulingDenialACL, error) {
	baseline, err := strictSchedulingDenialReadResource(ctx, t, owner.client, path, label+" baseline")
	if err != nil {
		return nil, err
	}
	controller := &strictSchedulingDenialACL{owner: owner, grantee: grantee, path: strictPrincipalMatchPath(path), filterScheduling: filterScheduling, baseline: baseline}
	if err := strictSchedulingDenialReadCurrent(ctx, t, grantee.client, baseline, label+" baseline current"); err != nil {
		return nil, err
	}
	controller.baselineCurrent = baseline.current
	return controller, nil
}

func strictSchedulingDenialIntersection(values map[strictACEvaluationKey]bool, wanted map[strictACEvaluationKey]bool) bool {
	for key := range values {
		if wanted[key] {
			return true
		}
	}
	return false
}

func strictSchedulingDenialFilterACE(ace strictACEvaluationACE, tree *strictACEvaluationTree) (*strictXMLNode, bool, error) {
	scheduling := strictSchedulingDenialAll()
	clauseName := "deny"
	if ace.grant {
		clauseName = "grant"
	}
	clause := strictXMLFirst(ace.raw, davNamespace, clauseName)
	copy := strictACEvaluationCopyXML(ace.raw)
	copyClause := strictXMLFirst(copy, davNamespace, clauseName)
	copyClause.Children = nil
	kept := false
	for _, wrapper := range strictXMLChildren(clause, davNamespace, "privilege") {
		key, err := strictACEvaluationPrivilegeWrapper(wrapper)
		if err != nil {
			return nil, false, err
		}
		expanded := tree.nodes[key].closure
		hasScheduling := strictSchedulingDenialIntersection(expanded, scheduling)
		hasOther := false
		for expandedKey := range expanded {
			if !scheduling[expandedKey] {
				hasOther = true
				break
			}
		}
		if hasScheduling && hasOther {
			return nil, false, strictACEvaluationSkipf("matching ACE privilege %s mixes scheduling and unrelated privileges", strictACEvaluationKeyString(key))
		}
		if hasScheduling {
			continue
		}
		copyClause.Children = append(copyClause.Children, strictACEvaluationCopyXML(wrapper))
		kept = true
	}
	return copy, kept, nil
}

func strictSchedulingDenialExpectedCurrent(baseline map[strictACEvaluationKey]bool, tree *strictACEvaluationTree, grants []strictACEvaluationKey, filterScheduling bool) map[strictACEvaluationKey]bool {
	expected := map[strictACEvaluationKey]bool{}
	scheduling := strictSchedulingDenialAll()
	for key := range baseline {
		if !filterScheduling || !scheduling[key] {
			expected[key] = true
		}
	}
	for _, grant := range grants {
		for key := range tree.nodes[grant].nonAbstract {
			expected[key] = true
		}
	}
	return expected
}

func strictSchedulingDenialDirectSignatures(resource *strictACEvaluationResource) []string {
	var values []string
	for _, ace := range resource.aces {
		if !ace.protected && !ace.inherited {
			values = append(values, ace.signature)
		}
	}
	return values
}

func strictSchedulingDenialVerifyCurrent(t *harness.T, label string, got, want map[strictACEvaluationKey]bool) error {
	if reflect.DeepEqual(got, want) {
		return nil
	}
	missing, unexpected := strictACEvaluationDifference(got, want)
	t.Errorf("%s: current-user-privilege-set missing %q unexpected %q", label, missing, unexpected)
	return fmt.Errorf("%s: current-user-privilege-set missing %q unexpected %q", label, missing, unexpected)
}

func (c *strictSchedulingDenialACL) restore(ctx context.Context, t *harness.T, label string) error {
	if !c.active {
		return nil
	}
	body, err := strictACEvaluationRenderDocument(strictACEvaluationBaselineNodes(c.baseline))
	if err != nil {
		return err
	}
	accepted, err := strictSchedulingDenialSendACL(ctx, t, c.owner.client, c.path, body, label+" restore")
	if err != nil {
		return err
	}
	if !accepted {
		return fmt.Errorf("%s baseline ACL restoration was refused", label)
	}
	after, err := strictSchedulingDenialReadResource(ctx, t, c.owner.client, c.path, label+" restored")
	if err != nil {
		return err
	}
	if err := strictACEvaluationVerifyBaselineResource(t, c.baseline, after, label+" restored"); err != nil {
		return err
	}
	if err := strictSchedulingDenialReadCurrent(ctx, t, c.grantee.client, after, label+" restored current"); err != nil {
		return err
	}
	if err := strictSchedulingDenialVerifyCurrent(t, label+" restored current", after.current, c.baselineCurrent); err != nil {
		return err
	}
	c.active = false
	c.current = nil
	return nil
}

func (c *strictSchedulingDenialACL) apply(ctx context.Context, t *harness.T, grants []strictACEvaluationKey, label string) (result error) {
	if c.active {
		return fmt.Errorf("%s ACL controller is already active", label)
	}
	defer func() {
		if result != nil && c.active {
			if err := c.restore(ctx, t, label+" failed-setup"); err != nil {
				result = fmt.Errorf("%v; failed-setup restoration: %w", result, err)
			}
		}
	}()
	scheduling := strictSchedulingDenialAll()
	var nodes []*strictXMLNode
	for _, ace := range c.baseline.aces {
		matched := false
		known := true
		var err error
		if c.filterScheduling {
			matched, known, err = strictACEvaluationMatchPrincipal(c.baseline, ace, c.grantee.identity, c.owner.client)
			if err != nil {
				return err
			}
			if !known {
				return strictACEvaluationSkipf("%s cannot evaluate ACE principal on %s", label, c.path)
			}
		}
		if c.filterScheduling && matched {
			expanded := strictACEvaluationExpand(ace, c.baseline.tree)
			if strictSchedulingDenialIntersection(expanded, scheduling) {
				if ace.protected || ace.inherited {
					return strictACEvaluationSkipf("%s protected or inherited scheduling ACE on %s cannot be isolated", label, c.path)
				}
				filtered, kept, err := strictSchedulingDenialFilterACE(ace, c.baseline.tree)
				if err != nil {
					return err
				}
				if kept {
					nodes = append(nodes, filtered)
				}
				continue
			}
		}
		if !ace.protected && !ace.inherited {
			nodes = append(nodes, strictACEvaluationCopyXML(ace.raw))
		}
	}
	allGrants := append(strictSchedulingDenialStandard(c.baseline.tree), grants...)
	for _, key := range allGrants {
		entry := c.baseline.tree.nodes[key]
		if entry == nil || entry.abstract {
			return strictACEvaluationSkipf("%s privilege %s is absent or abstract on %s", label, strictACEvaluationKeyString(key), c.path)
		}
	}
	grant := strictACEvaluationMakeACE(c.grantee.principal, true, allGrants)
	nodes = append(nodes, grant)
	body, err := strictACEvaluationRenderDocument(nodes)
	if err != nil {
		return err
	}
	var signatures []string
	for _, node := range nodes {
		signature, err := strictACEvaluationCanonical(node, c.owner.client, c.path, true)
		if err != nil {
			return err
		}
		signatures = append(signatures, signature)
	}
	accepted, err := strictSchedulingDenialSendACL(ctx, t, c.owner.client, c.path, body, label)
	if err != nil {
		return err
	}
	if !accepted {
		after, readErr := strictSchedulingDenialReadResource(ctx, t, c.owner.client, c.path, label+" refused")
		if readErr != nil {
			c.active = true
			return readErr
		}
		verifyErr := strictACEvaluationVerifyBaselineResource(t, c.baseline, after, label+" refused")
		currentReadErr := strictSchedulingDenialReadCurrent(ctx, t, c.grantee.client, after, label+" refused current")
		var currentVerifyErr error
		if currentReadErr == nil {
			currentVerifyErr = strictSchedulingDenialVerifyCurrent(t, label+" refused current", after.current, c.baselineCurrent)
		}
		if verifyErr != nil || currentReadErr != nil || currentVerifyErr != nil {
			c.active = true
			if err := c.restore(ctx, t, label+" refused-mutation cleanup"); err != nil {
				return fmt.Errorf("refused ACL state could not be verified; restoration: %w", err)
			}
			return fmt.Errorf("refused ACL request on %s changed or obscured state", c.path)
		}
		return strictACEvaluationSkipf("%s ACL request on %s was refused without mutation", label, c.path)
	}
	c.active = true
	after, err := strictSchedulingDenialReadResource(ctx, t, c.owner.client, c.path, label+" read-back")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(strictSchedulingDenialDirectSignatures(after), signatures) {
		t.Errorf("%s: direct ACE sequence differs from the controlled request", label)
		return fmt.Errorf("%s: direct ACE sequence differs from the controlled request", label)
	}
	if err := strictSchedulingDenialReadCurrent(ctx, t, c.grantee.client, after, label+" current"); err != nil {
		return err
	}
	expected := strictSchedulingDenialExpectedCurrent(c.baselineCurrent, c.baseline.tree, allGrants, c.filterScheduling)
	if err := strictSchedulingDenialVerifyCurrent(t, label+" current", after.current, expected); err != nil {
		return err
	}
	c.current = after.current
	return nil
}
