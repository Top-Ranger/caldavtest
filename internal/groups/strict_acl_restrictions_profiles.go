package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"path"
	"reflect"
	"sort"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictACLRestrictionCandidate struct {
	label         string
	choice        *strictXMLNode
	key           string
	identity      *strictACEvaluationIdentity
	authenticated bool
}

func strictACLRestrictionHref(value string) *strictXMLNode {
	return &strictXMLNode{Name: xmlNameDAV("href"), Text: value}
}

func xmlNameDAV(local string) xml.Name {
	return xml.Name{Space: davNamespace, Local: local}
}

func strictACLRestrictionPseudo(local string) *strictXMLNode {
	return &strictXMLNode{Name: xmlNameDAV(local)}
}

func strictACLRestrictionCandidates(ctx context.Context, t *harness.T, state *strictACLRestrictionState, resource *strictACLRestrictionResource, withSecond bool) ([]strictACLRestrictionCandidate, error) {
	choices := []struct {
		label         string
		choice        *strictXMLNode
		identity      *strictACEvaluationIdentity
		authenticated bool
	}{
		{label: "current-user", choice: strictACLRestrictionHref(state.currentPrincipal), identity: &strictACEvaluationIdentity{matches: map[string]bool{state.currentPrincipal: true}}},
		{label: "authenticated", choice: strictACLRestrictionPseudo("authenticated"), authenticated: true},
	}
	if withSecond {
		identity, _, err := strictACLRestrictionSecondIdentity(ctx, t, state)
		if err != nil {
			return nil, err
		}
		keys := make([]string, 0, len(identity.matches))
		for key := range identity.matches {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			choices = append(choices, struct {
				label         string
				choice        *strictXMLNode
				identity      *strictACEvaluationIdentity
				authenticated bool
			}{label: "second-identity-" + key, choice: strictACLRestrictionHref(key), identity: identity})
		}
	}
	candidates := []strictACLRestrictionCandidate{}
	seen := map[string]bool{}
	for _, item := range choices {
		key, err := strictACLRestrictionPrincipalKey(t.Client, resource.path, item.choice)
		if err != nil {
			return nil, err
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		candidates = append(candidates, strictACLRestrictionCandidate{label: item.label, choice: item.choice, key: key, identity: item.identity, authenticated: item.authenticated})
	}
	return candidates, nil
}

func strictACLRestrictionPrivilegeOrder(resource *strictACLRestrictionResource, abstract bool) []strictACEvaluationKey {
	keys := []strictACEvaluationKey{}
	read := strictACEvaluationKey{space: davNamespace, local: "read"}
	if entry := resource.base.tree.nodes[read]; entry != nil && entry.abstract == abstract {
		keys = append(keys, read)
	}
	for _, key := range resource.base.tree.order {
		entry := resource.base.tree.nodes[key]
		if entry.abstract == abstract && key != read {
			keys = append(keys, key)
		}
	}
	return keys
}

func strictACLRestrictionPairAvailable(resource *strictACLRestrictionResource, candidate strictACLRestrictionCandidate, privilege strictACEvaluationKey, grant bool, cl *client.Client) (bool, error) {
	entry := resource.base.tree.nodes[privilege]
	if entry == nil {
		return false, fmt.Errorf("candidate privilege is not in the supported tree")
	}
	for _, ace := range resource.base.aces {
		if !ace.protected && !ace.inherited || ace.grant == grant || len(ace.principal.Children) != 1 {
			continue
		}
		overlap := ace.invert
		if !overlap && candidate.authenticated {
			choice := ace.principal.Children[0]
			overlap = choice.Name.Space != davNamespace || choice.Name.Local != "unauthenticated"
		}
		if !overlap && candidate.identity != nil {
			matched, known, err := strictACEvaluationMatchPrincipal(resource.base, ace, candidate.identity, cl)
			if err != nil {
				return false, err
			}
			if !known {
				return false, nil
			}
			overlap = matched
		}
		if !overlap && candidate.identity == nil && !candidate.authenticated {
			key, err := strictACLRestrictionPrincipalKey(cl, resource.path, ace.principal.Children[0])
			if err != nil {
				return false, err
			}
			overlap = key == candidate.key
		}
		if !overlap {
			continue
		}
		for _, existing := range ace.privileges {
			existingEntry := resource.base.tree.nodes[existing]
			for key := range entry.closure {
				if existingEntry.closure[key] {
					return false, nil
				}
			}
		}
	}
	return true, nil
}

func strictACLRestrictionChoosePair(ctx context.Context, t *harness.T, state *strictACLRestrictionState, resource *strictACLRestrictionResource, abstract, grant bool) (strictACLRestrictionCandidate, strictACEvaluationKey, error) {
	candidates, err := strictACLRestrictionCandidates(ctx, t, state, resource, false)
	if err != nil {
		return strictACLRestrictionCandidate{}, strictACEvaluationKey{}, err
	}
	for _, candidate := range candidates {
		for _, privilege := range strictACLRestrictionPrivilegeOrder(resource, abstract) {
			available, err := strictACLRestrictionPairAvailable(resource, candidate, privilege, grant, t.Client)
			if err != nil {
				return strictACLRestrictionCandidate{}, strictACEvaluationKey{}, err
			}
			if available {
				return candidate, privilege, nil
			}
		}
	}
	return strictACLRestrictionCandidate{}, strictACEvaluationKey{}, strictACEvaluationSkipf("no conflict-free principal/privilege candidate was discovered")
}

func strictACLRestrictionInsertACE(fixture *strictACLRestrictionFixture, nodes []*strictXMLNode, ace *strictXMLNode, grant bool) []*strictXMLNode {
	result := append([]*strictXMLNode(nil), nodes...)
	if fixture.baseline.restrictions.denyBeforeGrant && !grant {
		return append([]*strictXMLNode{ace}, result...)
	}
	return append(result, ace)
}

func strictACLRestrictionNotSupported(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	candidates, err := strictACLRestrictionCandidates(ctx, t, state, fixture.baseline, false)
	if err != nil {
		return false, err
	}
	if len(candidates) == 0 {
		return false, strictACEvaluationSkipf("no principal candidate was discovered")
	}
	privileges := strictACLRestrictionPrivilegeOrder(fixture.baseline, false)
	if len(privileges) == 0 {
		return false, strictACEvaluationSkipf("no non-abstract privilege was discovered")
	}
	unsupported := strictACEvaluationKey{space: "urn:caldavtest:acl-restrictions", local: "unsupported-19c-6"}
	ace := strictACLRestrictionMakeACE(candidates[0].choice, true, []strictACEvaluationKey{unsupported}, false)
	nodes := strictACLRestrictionInsertACE(fixture, strictACLRestrictionDirectNodes(fixture.baseline), ace, true)
	return strictACLRestrictionProbe(ctx, t, fixture, "not-supported-privilege", nodes, false, "19c.6 not-supported-privilege")
}

func strictACLRestrictionNoAbstract(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	candidate, privilege, err := strictACLRestrictionChoosePair(ctx, t, state, fixture.baseline, true, true)
	if err != nil {
		return false, err
	}
	ace := strictACLRestrictionMakeACE(candidate.choice, true, []strictACEvaluationKey{privilege}, false)
	nodes := strictACLRestrictionInsertACE(fixture, strictACLRestrictionDirectNodes(fixture.baseline), ace, true)
	return strictACLRestrictionProbe(ctx, t, fixture, "no-abstract", nodes, false, "19c.6 no-abstract")
}

func strictACLRestrictionRecognized(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	unknown := strictACLRestrictionChild(path.Dir(state.currentPrincipal), t.Fixtures.Path("acl-restrictions-missing-principal"))
	resolved, err := strictPrincipalSearchResolve(t.Client, unknown)
	if err != nil {
		return false, err
	}
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: resolved, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, "19c.6 recognized-principal absence preflight", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return false, strictACEvaluationSkipf("unknown-principal preflight returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusNotFound {
		return false, strictACLRestrictionFail(t, "19c.6 recognized-principal preflight", fmt.Errorf("returned HTTP %d, want 404 for a unique absent principal", response.Status))
	}
	privileges := strictACLRestrictionPrivilegeOrder(fixture.baseline, false)
	if len(privileges) == 0 {
		return false, strictACEvaluationSkipf("no non-abstract privilege was discovered")
	}
	ace := strictACLRestrictionMakeACE(strictACLRestrictionHref(resolved), true, privileges[:1], false)
	nodes := strictACLRestrictionInsertACE(fixture, strictACLRestrictionDirectNodes(fixture.baseline), ace, true)
	return strictACLRestrictionProbe(ctx, t, fixture, "recognized-principal", nodes, false, "19c.6 recognized-principal")
}

func strictACLRestrictionGrantOnly(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	if !fixture.baseline.restrictions.grantOnly {
		return false, strictACEvaluationSkipf("DAV:grant-only is not advertised")
	}
	candidate, privilege, err := strictACLRestrictionChoosePair(ctx, t, state, fixture.baseline, false, false)
	if err != nil {
		return false, err
	}
	ace := strictACLRestrictionMakeACE(candidate.choice, false, []strictACEvaluationKey{privilege}, false)
	nodes := strictACLRestrictionInsertACE(fixture, strictACLRestrictionDirectNodes(fixture.baseline), ace, false)
	return strictACLRestrictionProbe(ctx, t, fixture, "grant-only", nodes, false, "19c.6 grant-only")
}

func strictACLRestrictionNoInvert(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	if !fixture.baseline.restrictions.noInvert {
		return false, strictACEvaluationSkipf("DAV:no-invert is not advertised")
	}
	candidate, privilege, err := strictACLRestrictionChoosePair(ctx, t, state, fixture.baseline, false, true)
	if err != nil {
		return false, err
	}
	ace := strictACLRestrictionMakeACE(candidate.choice, true, []strictACEvaluationKey{privilege}, true)
	nodes := strictACLRestrictionInsertACE(fixture, strictACLRestrictionDirectNodes(fixture.baseline), ace, true)
	return strictACLRestrictionProbe(ctx, t, fixture, "no-invert", nodes, false, "19c.6 no-invert")
}

func strictACLRestrictionDenyBeforeGrant(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	if !fixture.baseline.restrictions.denyBeforeGrant || fixture.baseline.restrictions.grantOnly {
		return false, strictACEvaluationSkipf("deny-before-grant is absent or confounded by grant-only")
	}
	candidate, privilege, err := strictACLRestrictionChoosePair(ctx, t, state, fixture.baseline, false, false)
	if err != nil {
		return false, err
	}
	grantAvailable, err := strictACLRestrictionPairAvailable(fixture.baseline, candidate, privilege, true, t.Client)
	if err != nil {
		return false, err
	}
	if !grantAvailable {
		return false, strictACEvaluationSkipf("no candidate is conflict-free in both grant and deny directions")
	}
	nodes := strictACLRestrictionDirectNodes(fixture.baseline)
	nodes = append(nodes, strictACLRestrictionMakeACE(candidate.choice, true, []strictACEvaluationKey{privilege}, false))
	nodes = append(nodes, strictACLRestrictionMakeACE(candidate.choice, false, []strictACEvaluationKey{privilege}, false))
	return strictACLRestrictionProbe(ctx, t, fixture, "deny-before-grant", nodes, false, "19c.6 deny-before-grant")
}

func strictACLRestrictionMissingRequired(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	required := fixture.baseline.restrictions.required
	if len(required) == 0 {
		return false, strictACEvaluationSkipf("DAV:required-principal is not advertised")
	}
	for _, choice := range required {
		satisfied, err := strictACLRestrictionRequiredSatisfied(fixture.baseline, choice, fixture.baseline.base.aces, t.Client)
		if err != nil {
			return false, err
		}
		if !satisfied {
			return false, strictACEvaluationSkipf("baseline does not satisfy every required principal")
		}
	}
	for index, ace := range fixture.baseline.base.aces {
		if ace.protected || ace.inherited || ace.invert {
			continue
		}
		remaining := []strictACEvaluationACE{}
		remaining = append(remaining, fixture.baseline.base.aces[:index]...)
		remaining = append(remaining, fixture.baseline.base.aces[index+1:]...)
		missing := 0
		for _, choice := range required {
			satisfied, err := strictACLRestrictionRequiredSatisfied(fixture.baseline, choice, remaining, t.Client)
			if err != nil {
				return false, err
			}
			if !satisfied {
				missing++
			}
		}
		if missing == 0 {
			continue
		}
		nodes := []*strictXMLNode{}
		for _, node := range strictACLRestrictionDirectNodes(fixture.baseline) {
			if node != ace.raw {
				nodes = append(nodes, node)
			}
		}
		return strictACLRestrictionProbe(ctx, t, fixture, "missing-required-principal", nodes, false, "19c.6 missing-required-principal")
	}
	return false, strictACEvaluationSkipf("no removable direct ACE isolates a required principal")
}

func strictACLRestrictionProtected(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	for _, ace := range fixture.baseline.base.aces {
		if !ace.protected || ace.invert || len(ace.privileges) == 0 || len(ace.principal.Children) != 1 {
			continue
		}
		grant := !ace.grant
		if !grant && fixture.baseline.restrictions.grantOnly {
			continue
		}
		conflict := strictACLRestrictionMakeACE(ace.principal.Children[0], grant, ace.privileges, false)
		nodes := strictACLRestrictionInsertACE(fixture, strictACLRestrictionDirectNodes(fixture.baseline), conflict, grant)
		return strictACLRestrictionProbe(ctx, t, fixture, "no-protected-ace-conflict", nodes, false, "19c.6 no-protected-ace-conflict")
	}
	return false, strictACEvaluationSkipf("no visible protected ACE supports an isolated conflict")
}

func strictACLRestrictionNoACEConflict(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	nodes := strictACLRestrictionDirectNodes(fixture.baseline)
	duplicateIndex := -1
	var duplicate *strictXMLNode
	for _, ace := range fixture.baseline.base.aces {
		if ace.protected || ace.inherited || ace.invert || fixture.baseline.restrictions.grantOnly && !ace.grant {
			continue
		}
		for nodeIndex, node := range nodes {
			if node == ace.raw {
				duplicateIndex = nodeIndex
				duplicate = strictACEvaluationCopyXML(ace.raw)
				break
			}
		}
		if duplicate != nil {
			break
		}
	}
	if duplicate == nil {
		candidate, privilege, err := strictACLRestrictionChoosePair(ctx, t, state, fixture.baseline, false, true)
		if err != nil {
			return false, err
		}
		duplicate = strictACLRestrictionMakeACE(candidate.choice, true, []strictACEvaluationKey{privilege}, false)
		nodes = append(nodes, duplicate)
		duplicateIndex = len(nodes) - 1
	}
	nodes = append(nodes, nil)
	copy(nodes[duplicateIndex+2:], nodes[duplicateIndex+1:])
	nodes[duplicateIndex+1] = strictACEvaluationCopyXML(duplicate)
	return strictACLRestrictionProbe(ctx, t, fixture, "no-ace-conflict", nodes, true, "19c.6 no-ace-conflict")
}

func strictACLRestrictionAllowed(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	privileges := strictACLRestrictionPrivilegeOrder(fixture.baseline, false)
	if len(privileges) == 0 {
		return false, strictACEvaluationSkipf("no non-abstract privilege was discovered")
	}
	ace := strictACLRestrictionMakeACE(strictACLRestrictionPseudo("unauthenticated"), true, privileges[:1], false)
	nodes := strictACLRestrictionInsertACE(fixture, strictACLRestrictionDirectNodes(fixture.baseline), ace, true)
	return strictACLRestrictionProbe(ctx, t, fixture, "allowed-principal", nodes, true, "19c.6 allowed-principal")
}

func strictACLRestrictionLimited(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture) (bool, error) {
	candidates, err := strictACLRestrictionCandidates(ctx, t, state, fixture.baseline, true)
	if err != nil {
		return false, err
	}
	type pair struct {
		candidate strictACLRestrictionCandidate
		privilege strictACEvaluationKey
	}
	pairs := []pair{}
	seen := map[string]bool{}
	for _, candidate := range candidates {
		for _, privilege := range strictACLRestrictionPrivilegeOrder(fixture.baseline, false) {
			available, err := strictACLRestrictionPairAvailable(fixture.baseline, candidate, privilege, true, t.Client)
			if err != nil {
				return false, err
			}
			key := candidate.key + " " + strictACEvaluationKeyString(privilege)
			if available && !seen[key] {
				seen[key] = true
				pairs = append(pairs, pair{candidate: candidate, privilege: privilege})
			}
		}
	}
	if len(pairs) == 0 {
		return false, strictACEvaluationSkipf("no unique ACE candidates were discovered for the limit probe")
	}
	if len(pairs) > 12 {
		pairs = pairs[:12]
	}
	if err := strictACLRestrictionControl(ctx, t, fixture, "19c.6 limited-number-of-aces"); err != nil {
		return false, err
	}
	for count := 1; count <= len(pairs); count++ {
		nodes := strictACLRestrictionDirectNodes(fixture.baseline)
		for _, item := range pairs[:count] {
			nodes = append(nodes, strictACLRestrictionMakeACE(item.candidate.choice, true, []strictACEvaluationKey{item.privilege}, false))
		}
		label := fmt.Sprintf("19c.6 limited-number-of-aces probe %d", count)
		response, err := strictACLRestrictionSend(ctx, t, fixture, nodes, label)
		if err != nil {
			return false, err
		}
		if response.Status == http.StatusOK || response.Status == http.StatusNoContent {
			_, verifyErr := strictACLRestrictionVerifyAccepted(ctx, t, fixture.baseline, nodes, label+" accepted read-back")
			resetErr := strictACLRestrictionReset(ctx, t, fixture, label+" accepted")
			if verifyErr != nil {
				return true, verifyErr
			}
			if resetErr != nil {
				return true, resetErr
			}
			continue
		}
		stateErr := strictACLRestrictionVerifyFixture(ctx, t, fixture, label+" refusal read-back")
		if stateErr != nil {
			return true, stateErr
		}
		if response.Status != http.StatusForbidden && response.Status != http.StatusConflict {
			t.Notef("19c.6 limited-number-of-aces is inconclusive after HTTP %d at %d added ACEs", response.Status, count)
			return false, nil
		}
		matched, actual, parseErr := strictACLRestrictionParseError(response, "limited-number-of-aces")
		if parseErr != nil || !matched {
			t.Notef("19c.6 limited-number-of-aces is inconclusive at %d added ACEs: preconditions %v, error %v", count, actual, parseErr)
			return false, nil
		}
		return true, nil
	}
	if err := strictACLRestrictionVerifyFixture(ctx, t, fixture, "19c.6 limited-number-of-aces cap read-back"); err != nil {
		return true, err
	}
	t.Notef("19c.6 limited-number-of-aces is inconclusive because %d added ACEs were accepted and restored", len(pairs))
	return false, nil
}

func strictACLRestrictionInheritedAccepted(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture, nodes []*strictXMLNode, label string) error {
	after, err := strictACLRestrictionVerifyAccepted(ctx, t, fixture.baseline, nodes, label+" accepted read-back")
	if err != nil {
		return err
	}
	identity, _, err := strictACLRestrictionSecondIdentity(ctx, t, state)
	if err != nil {
		return err
	}
	expected, err := strictACEvaluationReferenceCurrent(after.base, identity, t.Client2)
	if err != nil {
		return err
	}
	if err := strictACEvaluationReadCurrent(ctx, t, after.base, label+" accepted current privileges"); err != nil {
		return err
	}
	if !reflect.DeepEqual(expected, after.base.current) {
		return strictACLRestrictionFail(t, label, fmt.Errorf("accepted inherited conflict current-user privileges differ from ordered evaluation"))
	}
	read := strictACEvaluationKey{space: davNamespace, local: "read"}
	allowed, err := strictACEvaluationEvaluate(after.base, identity, t.Client2, map[strictACEvaluationKey]bool{read: true})
	if err != nil {
		return err
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: http.MethodGet, Path: fixture.sentinel, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" second-user sentinel GET", response)
	if allowed {
		if response.Status != http.StatusOK || !reflect.DeepEqual(response.Body, fixture.body) {
			return strictACLRestrictionFail(t, label, fmt.Errorf("ordered grant allowed GET but response was HTTP %d body %q", response.Status, response.Body))
		}
	} else {
		if response.Status != http.StatusForbidden && response.Status != http.StatusNotFound {
			return strictACLRestrictionFail(t, label, fmt.Errorf("ordered deny produced GET HTTP %d, want 403/404", response.Status))
		}
		if !strictExpectNeedPrivileges(t, label+" second-user denial", response) {
			return fmt.Errorf("ordered deny error shape differs")
		}
	}
	return nil
}

func strictACLRestrictionInheritedProbe(ctx context.Context, t *harness.T, state *strictACLRestrictionState, fixture *strictACLRestrictionFixture, nodes []*strictXMLNode) (bool, error) {
	label := "19c.6 no-inherited-ace-conflict"
	if err := strictACLRestrictionControl(ctx, t, fixture, label); err != nil {
		return false, err
	}
	response, err := strictACLRestrictionSend(ctx, t, fixture, nodes, label)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusOK || response.Status == http.StatusNoContent {
		verifyErr := strictACLRestrictionInheritedAccepted(ctx, t, state, fixture, nodes, label)
		resetErr := strictACLRestrictionReset(ctx, t, fixture, label+" accepted")
		stateErr := strictACLRestrictionVerifyFixture(ctx, t, fixture, label+" accepted restored")
		if verifyErr != nil {
			return true, verifyErr
		}
		if resetErr != nil {
			return true, resetErr
		}
		if stateErr != nil {
			return true, stateErr
		}
		t.Notef("19c.6 inherited conflict was accepted, evaluated in ACE order, and restored")
		return true, nil
	}
	stateErr := strictACLRestrictionVerifyFixture(ctx, t, fixture, label+" refusal read-back")
	if stateErr != nil {
		return true, stateErr
	}
	if response.Status != http.StatusForbidden && response.Status != http.StatusConflict {
		return true, strictACLRestrictionFail(t, label, fmt.Errorf("returned HTTP %d, want 403/409 or accepted 200/204", response.Status))
	}
	matched, actual, parseErr := strictACLRestrictionParseError(response, "no-inherited-ace-conflict")
	if parseErr != nil {
		return true, strictACLRestrictionFail(t, label, parseErr)
	}
	if !matched {
		return true, strictACLRestrictionFail(t, label, fmt.Errorf("returned preconditions %v, want DAV:no-inherited-ace-conflict", actual))
	}
	return true, nil
}

func strictACLRestrictionInherited(ctx context.Context, t *harness.T, state *strictACLRestrictionState, parent *strictACLRestrictionFixture) (bool, error) {
	_, principal, err := strictACLRestrictionSecondIdentity(ctx, t, state)
	if err != nil {
		return false, err
	}
	read := strictACEvaluationKey{space: davNamespace, local: "read"}
	entry := parent.baseline.base.tree.nodes[read]
	if entry == nil || entry.abstract {
		return false, strictACEvaluationSkipf("DAV:read is not a supported non-abstract privilege")
	}
	choice := strictACLRestrictionHref(principal)
	grant := strictACLRestrictionMakeACE(choice, true, []strictACEvaluationKey{read}, false)
	parentNodes := strictACLRestrictionInsertACE(parent, strictACLRestrictionDirectNodes(parent.baseline), grant, true)
	response, err := strictACLRestrictionSend(ctx, t, parent, parentNodes, "19c.6 inherited parent setup")
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return false, strictACEvaluationSkipf("inherited parent setup returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return false, strictACLRestrictionFail(t, "19c.6 inherited parent setup", fmt.Errorf("returned HTTP %d, want 200/204", response.Status))
	}
	if _, err := strictACLRestrictionVerifyAccepted(ctx, t, parent.baseline, parentNodes, "19c.6 inherited parent setup read-back"); err != nil {
		return false, err
	}
	childPath := strictACLRestrictionChild(parent.path, "child")
	if err := strictACLRestrictionAddCollection(ctx, t, state, childPath); err != nil {
		return false, err
	}
	child := &strictACLRestrictionFixture{name: "inherited-child", path: childPath, sentinel: strictACLRestrictionChild(childPath, "sentinel.txt"), body: []byte("inherited-child-sentinel")}
	if err := strictACLRestrictionAddFile(ctx, t, state, child.sentinel, child.body); err != nil {
		return false, err
	}
	child.baseline, err = strictACLRestrictionRead(ctx, t, child.path, "19c.6 inherited child baseline")
	if err != nil {
		return false, err
	}
	var inherited *strictACEvaluationACE
	for index := range child.baseline.base.aces {
		ace := &child.baseline.base.aces[index]
		if !ace.inherited || ace.inheritedHref != parent.path || ace.grant == false || len(ace.principal.Children) != 1 {
			continue
		}
		key, err := strictACLRestrictionPrincipalKey(t.Client, child.path, ace.principal.Children[0])
		if err != nil {
			return false, err
		}
		principalKey, err := strictACLRestrictionPrincipalKey(t.Client, child.path, choice)
		if err != nil {
			return false, err
		}
		if key == principalKey && len(ace.privileges) == 1 && ace.privileges[0] == read {
			inherited = ace
			break
		}
	}
	if inherited == nil {
		return false, strictACEvaluationSkipf("child did not dynamically inherit the parent grant with DAV:inherited")
	}
	for _, ace := range child.baseline.base.aces {
		if ace.protected || ace.inherited || len(ace.principal.Children) != 1 {
			continue
		}
		key, err := strictACLRestrictionPrincipalKey(t.Client, child.path, ace.principal.Children[0])
		if err != nil {
			return false, err
		}
		principalKey, err := strictACLRestrictionPrincipalKey(t.Client, child.path, choice)
		if err != nil {
			return false, err
		}
		if key == principalKey {
			for _, privilege := range ace.privileges {
				if privilege == read {
					return false, strictACEvaluationSkipf("child direct baseline already confounds the inherited read grant")
				}
			}
		}
	}
	conflict := strictACLRestrictionMakeACE(inherited.principal.Children[0], false, inherited.privileges, false)
	if child.baseline.restrictions.grantOnly {
		return false, strictACEvaluationSkipf("inherited grant conflict is confounded by grant-only")
	}
	nodes := strictACLRestrictionInsertACE(child, strictACLRestrictionDirectNodes(child.baseline), conflict, false)
	child.members, err = strictACEvaluationMembers(ctx, t, child.path, "19c.6 inherited child baseline members")
	if err != nil {
		return false, err
	}
	if err := strictACEvaluationExpectGET(ctx, t, child.sentinel, child.body, true, "19c.6 inherited child baseline sentinel"); err != nil {
		return false, err
	}
	return strictACLRestrictionInheritedProbe(ctx, t, state, child, nodes)
}

func strictACLRestrictionRunInherited(ctx context.Context, t *harness.T, state *strictACLRestrictionState) (bool, error) {
	if _, _, err := strictACLRestrictionSecondIdentity(ctx, t, state); err != nil {
		if strictACLRestrictionIsSkip(err) {
			t.Notef("19c.6 no-inherited-ace-conflict SKIP: %v", err)
			return false, nil
		}
		return false, err
	}
	return strictACLRestrictionRunProfile(ctx, t, state, "no-inherited-ace-conflict", func(parent *strictACLRestrictionFixture) (bool, error) {
		return strictACLRestrictionInherited(ctx, t, state, parent)
	})
}

func strictACLRestrictionProfiles(ctx context.Context, t *harness.T, state *strictACLRestrictionState) (int, error) {
	profiles := []struct {
		name string
		run  func(context.Context, *harness.T, *strictACLRestrictionState, *strictACLRestrictionFixture) (bool, error)
	}{
		{"not-supported-privilege", strictACLRestrictionNotSupported},
		{"no-abstract", strictACLRestrictionNoAbstract},
		{"recognized-principal", strictACLRestrictionRecognized},
		{"grant-only", strictACLRestrictionGrantOnly},
		{"no-invert", strictACLRestrictionNoInvert},
		{"deny-before-grant", strictACLRestrictionDenyBeforeGrant},
		{"missing-required-principal", strictACLRestrictionMissingRequired},
		{"no-protected-ace-conflict", strictACLRestrictionProtected},
		{"no-ace-conflict", strictACLRestrictionNoACEConflict},
		{"allowed-principal", strictACLRestrictionAllowed},
		{"limited-number-of-aces", strictACLRestrictionLimited},
	}
	applicable := 0
	for _, profile := range profiles {
		matched, err := strictACLRestrictionRunProfile(ctx, t, state, profile.name, func(fixture *strictACLRestrictionFixture) (bool, error) {
			return profile.run(ctx, t, state, fixture)
		})
		if err != nil {
			return applicable, err
		}
		if matched {
			applicable++
		}
	}
	matched, err := strictACLRestrictionRunInherited(ctx, t, state)
	if err != nil {
		return applicable, err
	}
	if matched {
		applicable++
	}
	return applicable, nil
}
