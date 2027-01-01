package groups

import (
	"encoding/xml"
	"errors"
	"fmt"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
)

const strictACEvaluationCaseID = "19c.5-aggregated-inherited-acl-evaluation"

type strictACEvaluationKey struct {
	space string
	local string
}

type strictACEvaluationPrivilege struct {
	name        strictACEvaluationKey
	abstract    bool
	children    []strictACEvaluationKey
	closure     map[strictACEvaluationKey]bool
	nonAbstract map[strictACEvaluationKey]bool
}

type strictACEvaluationTree struct {
	nodes map[strictACEvaluationKey]*strictACEvaluationPrivilege
	order []strictACEvaluationKey
}

type strictACEvaluationACE struct {
	raw           *strictXMLNode
	canonical     string
	signature     string
	principal     *strictXMLNode
	invert        bool
	grant         bool
	protected     bool
	inherited     bool
	inheritedHref string
	privileges    []strictACEvaluationKey
}

type strictACEvaluationResource struct {
	path              string
	tree              *strictACEvaluationTree
	acl               *strictXMLNode
	aces              []strictACEvaluationACE
	grantOnly         bool
	denyBeforeGrant   bool
	owner             []string
	group             []string
	principalResource bool
	inheritedACLSet   []string
	current           map[strictACEvaluationKey]bool
}

type strictACEvaluationIdentity struct {
	matches map[string]bool
}

type strictACEvaluationInconclusive struct {
	reason string
}

func (e *strictACEvaluationInconclusive) Error() string { return e.reason }

func strictACEvaluationSkipf(format string, args ...any) error {
	return &strictACEvaluationInconclusive{reason: fmt.Sprintf(format, args...)}
}

func strictACEvaluationIsSkip(err error) bool {
	var target *strictACEvaluationInconclusive
	return errors.As(err, &target)
}

func strictACEvaluationKeyString(key strictACEvaluationKey) string {
	return key.space + " " + key.local
}

func strictACEvaluationSortedKeys(values map[strictACEvaluationKey]bool) []strictACEvaluationKey {
	keys := make([]strictACEvaluationKey, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].space != keys[j].space {
			return keys[i].space < keys[j].space
		}
		return keys[i].local < keys[j].local
	})
	return keys
}

func strictACEvaluationSortedNodeKeys(values map[strictACEvaluationKey]*strictACEvaluationPrivilege) []strictACEvaluationKey {
	keys := make([]strictACEvaluationKey, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].space != keys[j].space {
			return keys[i].space < keys[j].space
		}
		return keys[i].local < keys[j].local
	})
	return keys
}

func strictACEvaluationPrivilegeWrapper(node *strictXMLNode) (strictACEvaluationKey, error) {
	if node == nil || node.Name.Space != davNamespace || node.Name.Local != "privilege" || len(node.Children) != 1 || strings.TrimSpace(node.Text) != "" {
		return strictACEvaluationKey{}, fmt.Errorf("invalid DAV:privilege wrapper")
	}
	privilege := node.Children[0]
	if len(privilege.Children) != 0 || strings.TrimSpace(privilege.Text) != "" {
		return strictACEvaluationKey{}, fmt.Errorf("privilege {%s}%s is not empty", privilege.Name.Space, privilege.Name.Local)
	}
	return strictACEvaluationKey{space: privilege.Name.Space, local: privilege.Name.Local}, nil
}

func strictACEvaluationParseTreeMode(property *strictXMLNode, requireDescriptions bool) (*strictACEvaluationTree, error) {
	if property == nil || property.Name.Space != davNamespace || property.Name.Local != "supported-privilege-set" {
		return nil, fmt.Errorf("invalid DAV:supported-privilege-set root")
	}
	tree := &strictACEvaluationTree{nodes: map[strictACEvaluationKey]*strictACEvaluationPrivilege{}}
	var walk func(*strictXMLNode, int) error
	walk = func(parent *strictXMLNode, depth int) error {
		if depth > 32 {
			return fmt.Errorf("supported privilege tree exceeds 32 levels")
		}
		for _, child := range strictXMLChildren(parent, davNamespace, "supported-privilege") {
			if strings.TrimSpace(child.Text) != "" {
				return fmt.Errorf("supported-privilege contains character data")
			}
			name, err := strictACEvaluationPrivilegeWrapper(strictXMLFirst(child, davNamespace, "privilege"))
			if err != nil {
				return err
			}
			if len(strictXMLChildren(child, davNamespace, "privilege")) != 1 {
				return fmt.Errorf("supported privilege {%s} has %d privilege wrappers", strictACEvaluationKeyString(name), len(strictXMLChildren(child, davNamespace, "privilege")))
			}
			if _, exists := tree.nodes[name]; exists {
				return fmt.Errorf("duplicate or recursive supported privilege {%s}", strictACEvaluationKeyString(name))
			}
			if len(strictXMLChildren(child, davNamespace, "abstract")) > 1 {
				return fmt.Errorf("supported privilege {%s} has duplicate abstract markers", strictACEvaluationKeyString(name))
			}
			descriptions := strictXMLChildren(child, davNamespace, "description")
			if requireDescriptions && (len(descriptions) != 1 || strictXMLAttr(descriptions[0], "http://www.w3.org/XML/1998/namespace", "lang") == "") {
				return fmt.Errorf("supported privilege {%s} requires one described xml:lang description", strictACEvaluationKeyString(name))
			}
			entry := &strictACEvaluationPrivilege{name: name, abstract: len(strictXMLChildren(child, davNamespace, "abstract")) == 1}
			tree.nodes[name] = entry
			tree.order = append(tree.order, name)
			if len(tree.nodes) > 256 {
				return fmt.Errorf("supported privilege tree exceeds 256 privileges")
			}
			for _, nested := range strictXMLChildren(child, davNamespace, "supported-privilege") {
				nestedName, nestedErr := strictACEvaluationPrivilegeWrapper(strictXMLFirst(nested, davNamespace, "privilege"))
				if nestedErr != nil {
					return nestedErr
				}
				entry.children = append(entry.children, nestedName)
			}
			if err := walk(child, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(property, 0); err != nil {
		return nil, err
	}
	visiting := map[strictACEvaluationKey]bool{}
	var closure func(strictACEvaluationKey) (map[strictACEvaluationKey]bool, error)
	closure = func(name strictACEvaluationKey) (map[strictACEvaluationKey]bool, error) {
		entry := tree.nodes[name]
		if entry == nil {
			return nil, fmt.Errorf("supported privilege tree references unknown {%s}", strictACEvaluationKeyString(name))
		}
		if entry.closure != nil {
			return entry.closure, nil
		}
		if visiting[name] {
			return nil, fmt.Errorf("supported privilege containment loop at {%s}", strictACEvaluationKeyString(name))
		}
		visiting[name] = true
		values := map[strictACEvaluationKey]bool{name: true}
		nonAbstract := map[strictACEvaluationKey]bool{}
		if !entry.abstract {
			nonAbstract[name] = true
		}
		for _, child := range entry.children {
			childClosure, err := closure(child)
			if err != nil {
				return nil, err
			}
			for key := range childClosure {
				values[key] = true
			}
			childEntry := tree.nodes[child]
			for key := range childEntry.nonAbstract {
				nonAbstract[key] = true
			}
		}
		delete(visiting, name)
		entry.closure = values
		entry.nonAbstract = nonAbstract
		return values, nil
	}
	for _, name := range tree.order {
		if _, err := closure(name); err != nil {
			return nil, err
		}
	}
	all := strictACEvaluationKey{space: davNamespace, local: "all"}
	if entry := tree.nodes[all]; entry != nil && len(entry.closure) != len(tree.nodes) {
		return nil, fmt.Errorf("DAV:all does not contain the entire supported privilege set")
	}
	write := strictACEvaluationKey{space: davNamespace, local: "write"}
	if entry := tree.nodes[write]; entry != nil {
		for _, local := range []string{"bind", "unbind", "write-properties", "write-content"} {
			key := strictACEvaluationKey{space: davNamespace, local: local}
			if !entry.closure[key] {
				return nil, fmt.Errorf("DAV:write omits required aggregated DAV:%s", local)
			}
		}
	}
	return tree, nil
}

func strictACEvaluationParseTree(property *strictXMLNode) (*strictACEvaluationTree, error) {
	return strictACEvaluationParseTreeMode(property, true)
}

func strictACEvaluationCopyXML(node *strictXMLNode) *strictXMLNode {
	if node == nil {
		return nil
	}
	copy := &strictXMLNode{Name: node.Name, Attr: append([]xml.Attr(nil), node.Attr...), Text: node.Text}
	for _, child := range node.Children {
		copy.Children = append(copy.Children, strictACEvaluationCopyXML(child))
	}
	return copy
}

func strictACEvaluationCanonical(node *strictXMLNode, cl *client.Client, resource string, signature bool) (string, error) {
	copy := strictACEvaluationCopyXML(node)
	var normalize func(*strictXMLNode) error
	normalize = func(current *strictXMLNode) error {
		children := current.Children
		current.Children = nil
		for _, child := range children {
			if signature && child.Name.Space == davNamespace && (child.Name.Local == "protected" || child.Name.Local == "inherited") {
				continue
			}
			if child.Name.Space == davNamespace && child.Name.Local == "href" {
				resolved, err := strictPrincipalSearchResolveResource(cl, resource, strictXMLText(child))
				if err != nil {
					return err
				}
				child.Text = resolved
			}
			if err := normalize(child); err != nil {
				return err
			}
			current.Children = append(current.Children, child)
		}
		return nil
	}
	if err := normalize(copy); err != nil {
		return "", err
	}
	return strictPrivateEventsPublicCanonical(copy), nil
}

func strictACEvaluationParseACLMode(property *strictXMLNode, cl *client.Client, resource string, tree *strictACEvaluationTree, allowEmptyClauses bool) ([]strictACEvaluationACE, error) {
	if property == nil || property.Name.Space != davNamespace || property.Name.Local != "acl" {
		return nil, fmt.Errorf("invalid DAV:acl root")
	}
	var aces []strictACEvaluationACE
	for _, node := range strictXMLChildren(property, davNamespace, "ace") {
		grant := strictXMLFirst(node, davNamespace, "grant")
		deny := strictXMLFirst(node, davNamespace, "deny")
		if grant != nil && deny != nil || grant == nil && deny == nil {
			return nil, fmt.Errorf("DAV:ace requires exactly one grant or deny")
		}
		principal := strictXMLFirst(node, davNamespace, "principal")
		invert := strictXMLFirst(node, davNamespace, "invert")
		if principal != nil && invert != nil || principal == nil && invert == nil {
			return nil, fmt.Errorf("DAV:ace requires exactly one principal or invert")
		}
		inverted := invert != nil
		if inverted {
			principal = strictXMLFirst(invert, davNamespace, "principal")
			if principal == nil || len(invert.Children) != 1 {
				return nil, fmt.Errorf("DAV:invert requires one DAV:principal")
			}
		}
		if principal == nil || len(principal.Children) != 1 {
			return nil, fmt.Errorf("DAV:principal requires exactly one principal choice")
		}
		protectedNodes := strictXMLChildren(node, davNamespace, "protected")
		inheritedNodes := strictXMLChildren(node, davNamespace, "inherited")
		if len(protectedNodes) > 1 || len(inheritedNodes) > 1 {
			return nil, fmt.Errorf("DAV:ace has duplicate protected or inherited markers")
		}
		ace := strictACEvaluationACE{raw: node, principal: principal, invert: inverted, grant: grant != nil, protected: len(protectedNodes) == 1, inherited: len(inheritedNodes) == 1}
		if ace.protected && (len(protectedNodes[0].Children) != 0 || strings.TrimSpace(protectedNodes[0].Text) != "") {
			return nil, fmt.Errorf("DAV:protected is not empty")
		}
		if ace.inherited {
			hrefs := strictXMLHrefs(inheritedNodes[0])
			if len(hrefs) != 1 || len(inheritedNodes[0].Children) != 1 || strings.TrimSpace(hrefs[0]) == "" {
				return nil, fmt.Errorf("DAV:inherited requires exactly one nonempty href")
			}
			resolved, err := strictPrincipalSearchResolveResource(cl, resource, hrefs[0])
			if err != nil {
				return nil, err
			}
			ace.inheritedHref = strictPrincipalMatchPath(resolved)
		}
		clause := grant
		if deny != nil {
			clause = deny
		}
		for _, wrapper := range strictXMLChildren(clause, davNamespace, "privilege") {
			name, err := strictACEvaluationPrivilegeWrapper(wrapper)
			if err != nil {
				return nil, err
			}
			entry := tree.nodes[name]
			if entry == nil {
				return nil, fmt.Errorf("ACE uses unsupported privilege {%s}", strictACEvaluationKeyString(name))
			}
			if entry.abstract {
				return nil, fmt.Errorf("ACE uses abstract privilege {%s}", strictACEvaluationKeyString(name))
			}
			ace.privileges = append(ace.privileges, name)
		}
		if !allowEmptyClauses && len(ace.privileges) == 0 || len(strictXMLChildren(clause, davNamespace, "privilege")) != len(clause.Children) {
			return nil, fmt.Errorf("DAV:grant or DAV:deny requires only privilege wrappers")
		}
		canonical, err := strictACEvaluationCanonical(node, cl, resource, false)
		if err != nil {
			return nil, err
		}
		signature, err := strictACEvaluationCanonical(node, cl, resource, true)
		if err != nil {
			return nil, err
		}
		ace.canonical = canonical
		ace.signature = signature
		aces = append(aces, ace)
	}
	if len(aces) != len(property.Children) {
		return nil, fmt.Errorf("DAV:acl contains unexpected child elements")
	}
	return aces, nil
}

func strictACEvaluationParseACL(property *strictXMLNode, cl *client.Client, resource string, tree *strictACEvaluationTree) ([]strictACEvaluationACE, error) {
	return strictACEvaluationParseACLMode(property, cl, resource, tree, false)
}

func strictACEvaluationExpand(ace strictACEvaluationACE, tree *strictACEvaluationTree) map[strictACEvaluationKey]bool {
	expanded := map[strictACEvaluationKey]bool{}
	for _, name := range ace.privileges {
		for key := range tree.nodes[name].closure {
			expanded[key] = true
		}
	}
	return expanded
}

func strictACEvaluationMatchPrincipal(resource *strictACEvaluationResource, ace strictACEvaluationACE, identity *strictACEvaluationIdentity, cl *client.Client) (bool, bool, error) {
	choice := ace.principal.Children[0]
	matched := false
	known := true
	switch {
	case choice.Name.Space == davNamespace && choice.Name.Local == "all":
		matched = true
	case choice.Name.Space == davNamespace && choice.Name.Local == "authenticated":
		matched = true
	case choice.Name.Space == davNamespace && choice.Name.Local == "unauthenticated":
		matched = false
	case choice.Name.Space == davNamespace && choice.Name.Local == "href":
		resolved, err := strictPrincipalSearchResolveResource(cl, resource.path, strictXMLText(choice))
		if err != nil {
			return false, false, err
		}
		matched = identity.matches[strictPrincipalMatchPath(resolved)]
	case choice.Name.Space == davNamespace && choice.Name.Local == "self":
		if resource.principalResource {
			known = false
		}
	case choice.Name.Space == davNamespace && choice.Name.Local == "property":
		if len(choice.Children) != 1 {
			return false, false, fmt.Errorf("DAV:property principal requires one property")
		}
		property := choice.Children[0]
		var hrefs []string
		switch {
		case property.Name.Space == davNamespace && property.Name.Local == "owner":
			hrefs = resource.owner
		case property.Name.Space == davNamespace && property.Name.Local == "group":
			hrefs = resource.group
		default:
			known = false
		}
		if known {
			if len(hrefs) > 1 {
				matched = false
			} else if len(hrefs) == 1 {
				matched = identity.matches[strictPrincipalMatchPath(hrefs[0])]
			}
		}
	default:
		known = false
	}
	if ace.invert {
		if !known {
			return false, false, nil
		}
		matched = !matched
	}
	return matched, known, nil
}

func strictACEvaluationEvaluate(resource *strictACEvaluationResource, identity *strictACEvaluationIdentity, cl *client.Client, required map[strictACEvaluationKey]bool) (bool, error) {
	granted := map[strictACEvaluationKey]bool{}
	for _, ace := range resource.aces {
		matched, known, err := strictACEvaluationMatchPrincipal(resource, ace, identity, cl)
		if err != nil {
			return false, err
		}
		if !known {
			return false, strictACEvaluationSkipf("ACE principal on %s cannot be evaluated from discovered properties", resource.path)
		}
		if !matched {
			continue
		}
		expanded := strictACEvaluationExpand(ace, resource.tree)
		if ace.grant {
			for key := range expanded {
				granted[key] = true
			}
			complete := true
			for key := range required {
				if !granted[key] {
					complete = false
					break
				}
			}
			if complete {
				return true, nil
			}
			continue
		}
		for key := range required {
			if expanded[key] && !granted[key] {
				return false, nil
			}
		}
	}
	return false, nil
}

func strictACEvaluationReferenceCurrent(resource *strictACEvaluationResource, identity *strictACEvaluationIdentity, cl *client.Client) (map[strictACEvaluationKey]bool, error) {
	current := map[strictACEvaluationKey]bool{}
	for _, name := range resource.tree.order {
		entry := resource.tree.nodes[name]
		if entry.abstract {
			continue
		}
		granted, err := strictACEvaluationEvaluate(resource, identity, cl, map[strictACEvaluationKey]bool{name: true})
		if err != nil {
			return nil, err
		}
		if granted {
			current[name] = true
		}
	}
	return current, nil
}

func strictACEvaluationDifference(actual, expected map[strictACEvaluationKey]bool) (missing, unexpected []string) {
	for key := range expected {
		if !actual[key] {
			missing = append(missing, strictACEvaluationKeyString(key))
		}
	}
	for key := range actual {
		if !expected[key] {
			unexpected = append(unexpected, strictACEvaluationKeyString(key))
		}
	}
	sort.Strings(missing)
	sort.Strings(unexpected)
	return missing, unexpected
}

func strictACEvaluationParseCurrent(property *strictXMLNode, tree *strictACEvaluationTree) (map[strictACEvaluationKey]bool, error) {
	if property == nil || property.Name.Space != davNamespace || property.Name.Local != "current-user-privilege-set" {
		return nil, fmt.Errorf("invalid DAV:current-user-privilege-set root")
	}
	current := map[strictACEvaluationKey]bool{}
	for _, child := range property.Children {
		name, err := strictACEvaluationPrivilegeWrapper(child)
		if err != nil {
			return nil, err
		}
		entry := tree.nodes[name]
		if entry == nil || entry.abstract {
			return nil, fmt.Errorf("current-user-privilege-set contains unsupported or abstract {%s}", strictACEvaluationKeyString(name))
		}
		if current[name] {
			return nil, fmt.Errorf("current-user-privilege-set contains duplicate {%s}", strictACEvaluationKeyString(name))
		}
		current[name] = true
	}
	return current, nil
}

func strictACEvaluationRequireProperty(response *strictXMLNode, space, local string, allowed ...int) (*strictXMLNode, int, error) {
	count := 0
	var value *strictXMLNode
	code := 0
	for _, propstat := range strictXMLChildren(response, davNamespace, "propstat") {
		prop := strictXMLFirst(propstat, davNamespace, "prop")
		for _, child := range strictXMLChildren(prop, space, local) {
			count++
			value = child
			parsed, err := dav.StatusCode(strictXMLText(strictXMLFirst(propstat, davNamespace, "status")))
			if err != nil {
				return nil, 0, err
			}
			code = parsed
		}
	}
	if count != 1 {
		return nil, 0, fmt.Errorf("property {%s}%s propstat count = %d, want 1", space, local, count)
	}
	for _, candidate := range allowed {
		if code == candidate {
			return value, code, nil
		}
	}
	return value, code, strictACEvaluationSkipf("property {%s}%s returned propstat %d", space, local, code)
}
