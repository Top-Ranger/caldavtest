package groups

import (
	"fmt"
	"sort"
	"strings"

	"caldavtest/internal/ical"
)

type strictITIPRule struct {
	Path     string
	Presence string
	Kind     string
}

type strictITIPTable struct {
	Component  string
	Method     string
	Rules      []strictITIPRule
	Exclusions [][2]string
}

type strictITIPNode struct {
	Name       string
	Properties []string
	Children   []*strictITIPNode
}

type strictITIPTemplate struct {
	Property  string
	Component *strictITIPNode
}

type strictITIPLocation struct {
	Parent *strictITIPNode
	Child  *strictITIPNode
	Index  int
}

func strictITIPPropertyName(line string) string {
	parts := strictICalSplitUnquoted(strings.TrimSpace(line), ':')
	if len(parts) == 0 {
		return ""
	}
	name := strictICalSplitUnquoted(parts[0], ';')[0]
	return strings.ToUpper(strings.TrimSpace(name))
}

func strictITIPPropertyValue(line string) string {
	parts := strictICalSplitUnquoted(strings.TrimSpace(line), ':')
	if len(parts) < 2 {
		return ""
	}
	return strings.Join(parts[1:], ":")
}

func strictITIPParse(body []byte) (*strictITIPNode, error) {
	var root *strictITIPNode
	var stack []*strictITIPNode
	for _, line := range ical.Unfold(string(body)) {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		upper := strings.ToUpper(trimmed)
		switch {
		case strings.HasPrefix(upper, "BEGIN:"):
			if len(stack) == 0 && root != nil {
				return nil, fmt.Errorf("multiple VCALENDAR roots")
			}
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("BEGIN:"):]))
			if name == "" {
				return nil, fmt.Errorf("empty component name")
			}
			node := &strictITIPNode{Name: name}
			if len(stack) == 0 {
				root = node
			} else {
				parent := stack[len(stack)-1]
				parent.Children = append(parent.Children, node)
			}
			stack = append(stack, node)
		case strings.HasPrefix(upper, "END:"):
			if len(stack) == 0 {
				return nil, fmt.Errorf("unexpected END:%s", trimmed[len("END:"):])
			}
			name := strings.ToUpper(strings.TrimSpace(trimmed[len("END:"):]))
			current := stack[len(stack)-1]
			if current.Name != name {
				return nil, fmt.Errorf("END:%s closes %s", name, current.Name)
			}
			stack = stack[:len(stack)-1]
		default:
			if len(stack) == 0 {
				return nil, fmt.Errorf("property outside VCALENDAR")
			}
			if strictITIPPropertyName(trimmed) == "" || !strings.Contains(trimmed, ":") {
				return nil, fmt.Errorf("malformed property %q", trimmed)
			}
			current := stack[len(stack)-1]
			current.Properties = append(current.Properties, trimmed)
		}
	}
	if len(stack) != 0 {
		return nil, fmt.Errorf("unclosed %s", stack[len(stack)-1].Name)
	}
	if root == nil || root.Name != "VCALENDAR" {
		return nil, fmt.Errorf("root is not VCALENDAR")
	}
	return root, nil
}

func strictITIPClone(node *strictITIPNode) *strictITIPNode {
	if node == nil {
		return nil
	}
	clone := &strictITIPNode{Name: node.Name, Properties: append([]string(nil), node.Properties...)}
	for _, child := range node.Children {
		clone.Children = append(clone.Children, strictITIPClone(child))
	}
	return clone
}

func strictITIPSerialize(root *strictITIPNode) []byte {
	var lines []string
	var appendNode func(*strictITIPNode)
	appendNode = func(node *strictITIPNode) {
		lines = append(lines, "BEGIN:"+node.Name)
		lines = append(lines, node.Properties...)
		for _, child := range node.Children {
			appendNode(child)
		}
		lines = append(lines, "END:"+node.Name)
	}
	appendNode(root)
	var folded []string
	for _, line := range lines {
		folded = append(folded, strictPayloadFoldLine(line, 75, true)...)
	}
	return []byte(strings.Join(folded, "\r\n") + "\r\n")
}

func strictITIPChildCount(node *strictITIPNode, name string) int {
	count := 0
	for _, child := range node.Children {
		if child.Name == name {
			count++
		}
	}
	return count
}

func strictITIPPropertyCount(node *strictITIPNode, name string) int {
	count := 0
	for _, line := range node.Properties {
		if strictITIPPropertyName(line) == name {
			count++
		}
	}
	return count
}

func strictITIPScopeCounts(root *strictITIPNode, path, kind string) []int {
	parts := strings.Split(path, "/")
	var walk func(*strictITIPNode, int) []int
	walk = func(node *strictITIPNode, index int) []int {
		name := parts[index]
		if index == len(parts)-1 {
			if kind == "P" {
				return []int{strictITIPPropertyCount(node, name)}
			}
			return []int{strictITIPChildCount(node, name)}
		}
		var counts []int
		for _, child := range node.Children {
			if child.Name == parts[index] {
				counts = append(counts, walk(child, index+1)...)
			}
		}
		return counts
	}
	return walk(root, 0)
}

func strictITIPLocations(root *strictITIPNode, path string) []strictITIPLocation {
	parts := strings.Split(path, "/")
	current := []strictITIPLocation{{Child: root, Index: -1}}
	for _, part := range parts {
		var next []strictITIPLocation
		for _, location := range current {
			for index, child := range location.Child.Children {
				if child.Name == part {
					next = append(next, strictITIPLocation{Parent: location.Child, Child: child, Index: index})
				}
			}
		}
		current = next
	}
	return current
}

func strictITIPParentNodes(root *strictITIPNode, path string) []*strictITIPNode {
	if path == "" {
		return []*strictITIPNode{root}
	}
	locations := strictITIPLocations(root, path)
	nodes := make([]*strictITIPNode, 0, len(locations))
	for _, location := range locations {
		nodes = append(nodes, location.Child)
	}
	return nodes
}

func strictITIPSplitRulePath(rule strictITIPRule) (string, string) {
	parts := strings.Split(rule.Path, "/")
	return strings.Join(parts[:len(parts)-1], "/"), parts[len(parts)-1]
}

func strictITIPRemove(root *strictITIPNode, rule strictITIPRule) error {
	parentPath, name := strictITIPSplitRulePath(rule)
	if rule.Kind == "P" {
		parents := strictITIPParentNodes(root, parentPath)
		if len(parents) == 0 {
			return fmt.Errorf("property parent %s not found", parentPath)
		}
		for _, parent := range parents {
			kept := parent.Properties[:0]
			for _, line := range parent.Properties {
				if strictITIPPropertyName(line) != name {
					kept = append(kept, line)
				}
			}
			parent.Properties = kept
		}
		return nil
	}
	locations := strictITIPLocations(root, rule.Path)
	if len(locations) == 0 {
		return fmt.Errorf("component %s not found", rule.Path)
	}
	removed := map[*strictITIPNode]bool{}
	for _, location := range locations {
		removed[location.Child] = true
	}
	for _, location := range locations {
		kept := location.Parent.Children[:0]
		for _, child := range location.Parent.Children {
			if !removed[child] {
				kept = append(kept, child)
			}
		}
		location.Parent.Children = kept
	}
	return nil
}

func strictITIPAdd(root *strictITIPNode, rule strictITIPRule, template strictITIPTemplate) error {
	parentPath, name := strictITIPSplitRulePath(rule)
	parents := strictITIPParentNodes(root, parentPath)
	if len(parents) == 0 {
		return fmt.Errorf("add parent %s not found", parentPath)
	}
	if rule.Kind == "P" {
		actual := strictITIPPropertyName(template.Property)
		if template.Property == "" || actual != name && !(name == "X-PROPERTY" && strings.HasPrefix(actual, "X-")) {
			return fmt.Errorf("property template for %s is invalid", rule.Path)
		}
		parents[0].Properties = append(parents[0].Properties, template.Property)
		return nil
	}
	if template.Component == nil || template.Component.Name != name && !(name == "X-COMPONENT" && strings.HasPrefix(template.Component.Name, "X-")) {
		return fmt.Errorf("component template for %s is invalid", rule.Path)
	}
	parents[0].Children = append(parents[0].Children, strictITIPClone(template.Component))
	return nil
}

func strictITIPDuplicate(root *strictITIPNode, rule strictITIPRule, template strictITIPTemplate) error {
	parentPath, name := strictITIPSplitRulePath(rule)
	if rule.Kind == "C" {
		locations := strictITIPLocations(root, rule.Path)
		if len(locations) == 0 {
			if err := strictITIPAdd(root, rule, template); err != nil {
				return err
			}
			return strictITIPAdd(root, rule, template)
		}
		location := locations[0]
		clone := strictITIPClone(location.Child)
		location.Parent.Children = append(location.Parent.Children, nil)
		copy(location.Parent.Children[location.Index+2:], location.Parent.Children[location.Index+1:])
		location.Parent.Children[location.Index+1] = clone
		return nil
	}
	parents := strictITIPParentNodes(root, parentPath)
	if len(parents) == 0 {
		return fmt.Errorf("duplicate parent %s not found", parentPath)
	}
	countName := name
	if name == "X-PROPERTY" {
		countName = strictITIPPropertyName(template.Property)
	}
	for strictITIPPropertyCount(parents[0], countName) < 2 {
		if err := strictITIPAdd(root, rule, template); err != nil {
			return err
		}
	}
	return nil
}

func strictITIPSetValue(root *strictITIPNode, path, value string) error {
	rule := strictITIPRule{Path: path, Kind: "P"}
	parentPath, name := strictITIPSplitRulePath(rule)
	parents := strictITIPParentNodes(root, parentPath)
	if len(parents) == 0 {
		return fmt.Errorf("value parent %s not found", parentPath)
	}
	changed := false
	for index, line := range parents[0].Properties {
		if strictITIPPropertyName(line) == name {
			parents[0].Properties[index] = name + ":" + value
			changed = true
			break
		}
	}
	if !changed {
		return fmt.Errorf("value property %s not found", path)
	}
	return nil
}

func strictITIPPresenceViolation(count int, presence string) bool {
	switch presence {
	case "1":
		return count != 1
	case "1+":
		return count < 1
	case "0":
		return count != 0
	case "0 or 1":
		return count > 1
	case "0+":
		return false
	default:
		return true
	}
}

func strictITIPValidate(root *strictITIPNode, table strictITIPTable) []string {
	var violations []string
	for _, rule := range table.Rules {
		for _, count := range strictITIPScopeCounts(root, rule.Path, rule.Kind) {
			if strictITIPPresenceViolation(count, rule.Presence) {
				violations = append(violations, rule.Path+" presence "+rule.Presence)
				break
			}
		}
	}
	for _, exclusion := range table.Exclusions {
		firstParent, _ := strictITIPSplitRulePath(strictITIPRule{Path: exclusion[0], Kind: "P"})
		secondParent, _ := strictITIPSplitRulePath(strictITIPRule{Path: exclusion[1], Kind: "P"})
		if firstParent != secondParent {
			violations = append(violations, "invalid exclusion scope "+exclusion[0]+"/"+exclusion[1])
			continue
		}
		firstName := exclusion[0][len(firstParent)+1:]
		secondName := exclusion[1][len(secondParent)+1:]
		if firstParent == "" {
			firstName = exclusion[0]
			secondName = exclusion[1]
		}
		parents := strictITIPParentNodes(root, firstParent)
		for _, parent := range parents {
			if strictITIPPropertyCount(parent, firstName) > 0 && strictITIPPropertyCount(parent, secondName) > 0 {
				violations = append(violations, "exclusion "+exclusion[0]+"/"+exclusion[1])
				break
			}
		}
	}
	for _, check := range []struct {
		name  string
		value string
	}{{"METHOD", table.Method}, {"VERSION", "2.0"}} {
		values := []string{}
		for _, line := range root.Properties {
			if strictITIPPropertyName(line) == check.name {
				values = append(values, strictITIPPropertyValue(line))
			}
		}
		if len(values) == 1 && !strings.EqualFold(strings.TrimSpace(values[0]), check.value) {
			violations = append(violations, check.name+" value")
		}
	}
	sort.Strings(violations)
	return violations
}

func strictITIPMutateBody(body []byte, table strictITIPTable, rule strictITIPRule, operation string, template strictITIPTemplate) ([]byte, error) {
	root, err := strictITIPParse(body)
	if err != nil {
		return nil, err
	}
	switch operation {
	case "missing":
		err = strictITIPRemove(root, rule)
	case "duplicate":
		err = strictITIPDuplicate(root, rule, template)
	case "add":
		err = strictITIPAdd(root, rule, template)
	default:
		err = fmt.Errorf("unknown mutation %s", operation)
	}
	if err != nil {
		return nil, err
	}
	return strictITIPSerialize(root), nil
}
