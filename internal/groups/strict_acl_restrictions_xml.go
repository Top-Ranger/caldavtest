package groups

import (
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictACLRestrictionCaseID = "19c.6-acl-restrictions-preconditions"

type strictACLRestrictionSet struct {
	raw             *strictXMLNode
	grantOnly       bool
	noInvert        bool
	denyBeforeGrant bool
	required        []*strictXMLNode
}

type strictACLRestrictionResource struct {
	path         string
	base         *strictACEvaluationResource
	restrictions strictACLRestrictionSet
}

func strictACLRestrictionValidateChoice(choice *strictXMLNode) error {
	if choice == nil {
		return fmt.Errorf("missing principal choice")
	}
	if choice.Name.Space == davNamespace && choice.Name.Local == "href" {
		if len(choice.Children) != 0 || strings.TrimSpace(choice.Text) == "" {
			return fmt.Errorf("DAV:href principal requires nonempty text only")
		}
		return nil
	}
	if choice.Name.Space == davNamespace && (choice.Name.Local == "all" || choice.Name.Local == "authenticated" || choice.Name.Local == "unauthenticated" || choice.Name.Local == "self") {
		if len(choice.Children) != 0 || strings.TrimSpace(choice.Text) != "" {
			return fmt.Errorf("DAV:%s principal is not empty", choice.Name.Local)
		}
		return nil
	}
	if choice.Name.Space == davNamespace && choice.Name.Local == "property" {
		if len(choice.Children) != 1 || strings.TrimSpace(choice.Text) != "" {
			return fmt.Errorf("DAV:property principal requires one identified property")
		}
		return nil
	}
	return fmt.Errorf("unsupported principal choice {%s}%s", choice.Name.Space, choice.Name.Local)
}

func strictACLRestrictionParseSet(property *strictXMLNode) (strictACLRestrictionSet, error) {
	set := strictACLRestrictionSet{}
	if property == nil {
		return set, nil
	}
	if property.Name.Space != davNamespace || property.Name.Local != "acl-restrictions" || strings.TrimSpace(property.Text) != "" {
		return set, fmt.Errorf("invalid DAV:acl-restrictions root")
	}
	set.raw = property
	markers := map[string]bool{}
	ranks := map[string]int{"grant-only": 0, "no-invert": 1, "deny-before-grant": 2, "required-principal": 3}
	previousRank := -1
	for _, child := range property.Children {
		if child.Name.Space != davNamespace {
			return set, fmt.Errorf("unexpected acl-restrictions child {%s}%s", child.Name.Space, child.Name.Local)
		}
		rank, ok := ranks[child.Name.Local]
		if !ok {
			return set, fmt.Errorf("unexpected acl-restrictions child DAV:%s", child.Name.Local)
		}
		if rank < previousRank {
			return set, fmt.Errorf("DAV:%s is out of acl-restrictions document order", child.Name.Local)
		}
		previousRank = rank
		switch child.Name.Local {
		case "grant-only", "no-invert", "deny-before-grant":
			if markers[child.Name.Local] || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
				return set, fmt.Errorf("duplicate or nonempty DAV:%s restriction", child.Name.Local)
			}
			markers[child.Name.Local] = true
			switch child.Name.Local {
			case "grant-only":
				set.grantOnly = true
			case "no-invert":
				set.noInvert = true
			case "deny-before-grant":
				set.denyBeforeGrant = true
			}
		case "required-principal":
			if markers[child.Name.Local] || strings.TrimSpace(child.Text) != "" {
				return set, fmt.Errorf("duplicate or invalid DAV:required-principal")
			}
			markers[child.Name.Local] = true
			category := ""
			for _, choice := range child.Children {
				if err := strictACLRestrictionValidateChoice(choice); err != nil {
					return set, err
				}
				choiceCategory := "href"
				if choice.Name.Space == davNamespace && choice.Name.Local == "property" {
					choiceCategory = "property"
				} else if choice.Name.Space == davNamespace && choice.Name.Local != "href" {
					choiceCategory = "pseudo"
				}
				if category == "" {
					category = choiceCategory
				} else if category != choiceCategory || category == "pseudo" {
					return set, fmt.Errorf("DAV:required-principal mixes principal choice categories")
				}
				set.required = append(set.required, choice)
			}
		default:
			return set, fmt.Errorf("unexpected acl-restrictions child DAV:%s", child.Name.Local)
		}
	}
	return set, nil
}

func strictACLRestrictionRead(ctx context.Context, t *harness.T, path, label string) (*strictACLRestrictionResource, error) {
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
	key := strictPrincipalMatchPath(path)
	base := &strictACEvaluationResource{path: key}
	supported, _, err := strictACEvaluationRequireProperty(target, davNamespace, "supported-privilege-set", http.StatusOK)
	if err != nil {
		return nil, err
	}
	base.tree, err = strictACEvaluationParseTree(supported)
	if err != nil {
		return nil, strictACEvaluationFail(t, label+" supported-privilege-set", err)
	}
	acl, _, err := strictACEvaluationRequireProperty(target, davNamespace, "acl", http.StatusOK)
	if err != nil {
		return nil, err
	}
	base.acl = acl
	base.aces, err = strictACEvaluationParseACL(acl, t.Client, key, base.tree)
	if err != nil {
		return nil, strictACEvaluationFail(t, label+" acl", err)
	}
	restrictions, code, err := strictACEvaluationRequireProperty(target, davNamespace, "acl-restrictions", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	set := strictACLRestrictionSet{}
	if code == http.StatusOK {
		set, err = strictACLRestrictionParseSet(restrictions)
		if err != nil {
			return nil, strictACEvaluationFail(t, label+" acl-restrictions", err)
		}
	}
	base.grantOnly = set.grantOnly
	base.denyBeforeGrant = set.denyBeforeGrant
	for _, property := range []struct {
		local string
		dest  *[]string
	}{{"owner", &base.owner}, {"group", &base.group}, {"inherited-acl-set", &base.inheritedACLSet}} {
		value, code, err := strictACEvaluationRequireProperty(target, davNamespace, property.local, http.StatusOK, http.StatusNotFound)
		if err != nil {
			return nil, err
		}
		if code != http.StatusOK {
			continue
		}
		for _, href := range strictXMLHrefs(value) {
			resolved, err := strictPrincipalSearchResolveResource(t.Client, key, href)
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
	base.principalResource = strictXMLFirst(resourceType, davNamespace, "principal") != nil
	return &strictACLRestrictionResource{path: key, base: base, restrictions: set}, nil
}

func strictACLRestrictionCanonical(node *strictXMLNode, cl *client.Client, resource string) (string, error) {
	if node == nil {
		return "", nil
	}
	return strictACEvaluationCanonical(node, cl, resource, false)
}

func strictACLRestrictionCanonicals(aces []strictACEvaluationACE, direct *bool) []string {
	values := []string{}
	for _, ace := range aces {
		if direct != nil && (ace.protected || ace.inherited) == *direct {
			continue
		}
		values = append(values, ace.canonical)
	}
	return values
}

func strictACLRestrictionSameProperties(before, after *strictACLRestrictionResource, cl *client.Client) (bool, error) {
	beforeRestrictions, err := strictACLRestrictionCanonical(before.restrictions.raw, cl, before.path)
	if err != nil {
		return false, err
	}
	afterRestrictions, err := strictACLRestrictionCanonical(after.restrictions.raw, cl, after.path)
	if err != nil {
		return false, err
	}
	equal := reflect.DeepEqual(before.base.tree, after.base.tree) &&
		before.base.grantOnly == after.base.grantOnly && before.base.denyBeforeGrant == after.base.denyBeforeGrant &&
		reflect.DeepEqual(before.base.owner, after.base.owner) && reflect.DeepEqual(before.base.group, after.base.group) &&
		reflect.DeepEqual(before.base.inheritedACLSet, after.base.inheritedACLSet) &&
		before.base.principalResource == after.base.principalResource && beforeRestrictions == afterRestrictions
	return equal, nil
}

func strictACLRestrictionEqual(before, after *strictACLRestrictionResource, cl *client.Client) (bool, error) {
	equal, err := strictACLRestrictionSameProperties(before, after, cl)
	if err != nil || !equal {
		return equal, err
	}
	return reflect.DeepEqual(strictACLRestrictionCanonicals(before.base.aces, nil), strictACLRestrictionCanonicals(after.base.aces, nil)), nil
}

func strictACLRestrictionVerifyUnchanged(ctx context.Context, t *harness.T, baseline *strictACLRestrictionResource, label string) error {
	after, err := strictACLRestrictionRead(ctx, t, baseline.path, label)
	if err != nil {
		return err
	}
	equal, err := strictACLRestrictionEqual(baseline, after, t.Client)
	if err != nil {
		return err
	}
	if !equal {
		return strictACEvaluationFail(t, label, fmt.Errorf("ACL, restrictions, supported privileges, or ownership changed"))
	}
	return nil
}

func strictACLRestrictionVerifyAccepted(ctx context.Context, t *harness.T, baseline *strictACLRestrictionResource, nodes []*strictXMLNode, label string) (*strictACLRestrictionResource, error) {
	after, err := strictACLRestrictionRead(ctx, t, baseline.path, label)
	if err != nil {
		return nil, err
	}
	equal, err := strictACLRestrictionSameProperties(baseline, after, t.Client)
	if err != nil {
		return nil, err
	}
	if !equal {
		return nil, strictACEvaluationFail(t, label, fmt.Errorf("non-ACE baseline properties changed"))
	}
	expected := []string{}
	for _, node := range nodes {
		canonical, err := strictACLRestrictionCanonical(node, t.Client, baseline.path)
		if err != nil {
			return nil, err
		}
		expected = append(expected, canonical)
	}
	direct := false
	protectedInheritedBefore := strictACLRestrictionCanonicals(baseline.base.aces, &direct)
	protectedInheritedAfter := strictACLRestrictionCanonicals(after.base.aces, &direct)
	direct = true
	directAfter := strictACLRestrictionCanonicals(after.base.aces, &direct)
	if !reflect.DeepEqual(expected, directAfter) || !reflect.DeepEqual(protectedInheritedBefore, protectedInheritedAfter) {
		return nil, strictACEvaluationFail(t, label, fmt.Errorf("accepted ACL does not exactly match the requested direct ACEs and preserved protected/inherited ACEs"))
	}
	return after, nil
}

func strictACLRestrictionDirectNodes(resource *strictACLRestrictionResource) []*strictXMLNode {
	return strictACEvaluationBaselineNodes(resource.base)
}

func strictACLRestrictionRender(nodes []*strictXMLNode) ([]byte, error) {
	return strictACEvaluationRenderDocument(nodes)
}

func strictACLRestrictionPrincipalKey(cl *client.Client, resource string, choice *strictXMLNode) (string, error) {
	if err := strictACLRestrictionValidateChoice(choice); err != nil {
		return "", err
	}
	wrapper := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "principal"}, Children: []*strictXMLNode{strictACEvaluationCopyXML(choice)}}
	return strictACLRestrictionCanonical(wrapper, cl, resource)
}

func strictACLRestrictionMakeACE(choice *strictXMLNode, grant bool, privileges []strictACEvaluationKey, invert bool) *strictXMLNode {
	ace := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "ace"}}
	principal := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "principal"}, Children: []*strictXMLNode{strictACEvaluationCopyXML(choice)}}
	if invert {
		ace.Children = append(ace.Children, &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "invert"}, Children: []*strictXMLNode{principal}})
	} else {
		ace.Children = append(ace.Children, principal)
	}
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

func strictACLRestrictionRequiredSatisfied(resource *strictACLRestrictionResource, required *strictXMLNode, aces []strictACEvaluationACE, cl *client.Client) (bool, error) {
	requiredKey, err := strictACLRestrictionPrincipalKey(cl, resource.path, required)
	if err != nil {
		return false, err
	}
	for _, ace := range aces {
		if ace.invert || len(ace.principal.Children) != 1 {
			continue
		}
		key, err := strictACLRestrictionPrincipalKey(cl, resource.path, ace.principal.Children[0])
		if err != nil {
			return false, err
		}
		if key == requiredKey {
			return true, nil
		}
	}
	return false, nil
}

var strictACLRestrictionPreconditions = map[string]bool{
	"no-ace-conflict": true, "no-protected-ace-conflict": true, "no-inherited-ace-conflict": true,
	"limited-number-of-aces": true, "deny-before-grant": true, "grant-only": true, "no-invert": true,
	"no-abstract": true, "not-supported-privilege": true, "missing-required-principal": true,
	"recognized-principal": true, "allowed-principal": true,
}

func strictACLRestrictionParseError(response *client.Response, expected string) (bool, []string, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return false, nil, fmt.Errorf("malformed DAV:error XML: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		return false, nil, fmt.Errorf("response root is not DAV:error")
	}
	actual := []string{}
	matches := 0
	for _, child := range root.Children {
		if child.Name.Space != davNamespace || !strictACLRestrictionPreconditions[child.Name.Local] {
			continue
		}
		actual = append(actual, child.Name.Local)
		if child.Name.Local == expected {
			matches++
		}
	}
	if matches > 1 {
		return false, actual, fmt.Errorf("DAV:%s appears %d times, want exactly one", expected, matches)
	}
	return matches == 1, actual, nil
}
