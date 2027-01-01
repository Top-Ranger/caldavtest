package groups

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictSchedulingPrivilegeDiscoveryCaseID = "19d.34d-scheduling-privilege-discovery"
const strictSchedulingPrivilegeMatrixCaseID = "19d.34d-scheduling-privilege-matrix"

type strictSchedulingPrivilegeCell struct {
	collection string
	component  string
	method     string
	allowed    []strictACEvaluationKey
	unrelated  []strictACEvaluationKey
}

type strictSchedulingPrivilegeProfile struct {
	cell      strictSchedulingPrivilegeCell
	privilege strictACEvaluationKey
}

func strictSchedulingPrivilegeKey(local string) strictACEvaluationKey {
	return strictACEvaluationKey{space: caldavNamespace, local: local}
}

func strictSchedulingPrivilegeDAVKey(local string) strictACEvaluationKey {
	return strictACEvaluationKey{space: davNamespace, local: local}
}

func strictSchedulingPrivilegeBranch(collection string) strictACEvaluationKey {
	if collection == "inbox" {
		return strictSchedulingPrivilegeKey("schedule-deliver")
	}
	return strictSchedulingPrivilegeKey("schedule-send")
}

func strictSchedulingPrivilegeApplicable(collection string) []strictACEvaluationKey {
	if collection == "inbox" {
		return []strictACEvaluationKey{
			strictSchedulingPrivilegeKey("schedule-deliver"),
			strictSchedulingPrivilegeKey("schedule-deliver-invite"),
			strictSchedulingPrivilegeKey("schedule-deliver-reply"),
			strictSchedulingPrivilegeKey("schedule-query-freebusy"),
		}
	}
	return []strictACEvaluationKey{
		strictSchedulingPrivilegeKey("schedule-send"),
		strictSchedulingPrivilegeKey("schedule-send-invite"),
		strictSchedulingPrivilegeKey("schedule-send-reply"),
		strictSchedulingPrivilegeKey("schedule-send-freebusy"),
	}
}

func strictSchedulingPrivilegeChildren(collection string) []strictACEvaluationKey {
	values := strictSchedulingPrivilegeApplicable(collection)
	return append([]strictACEvaluationKey(nil), values[1:]...)
}

func strictSchedulingPrivilegeCells() []strictSchedulingPrivilegeCell {
	var cells []strictSchedulingPrivilegeCell
	for _, collection := range []string{"inbox", "outbox"} {
		aggregate := strictSchedulingPrivilegeBranch(collection)
		prefix := "schedule-deliver-"
		freebusy := "schedule-query-freebusy"
		if collection == "outbox" {
			prefix = "schedule-send-"
			freebusy = "schedule-send-freebusy"
		}
		invite := strictSchedulingPrivilegeKey(prefix + "invite")
		reply := strictSchedulingPrivilegeKey(prefix + "reply")
		for _, component := range []string{"VEVENT", "VTODO"} {
			for _, method := range []string{"REQUEST", "REPLY", "ADD", "CANCEL"} {
				leaf := invite
				if method == "REPLY" {
					leaf = reply
				}
				cells = append(cells, strictSchedulingPrivilegeCell{collection: collection, component: component, method: method, allowed: []strictACEvaluationKey{aggregate, leaf}})
			}
		}
		cells = append(cells, strictSchedulingPrivilegeCell{collection: collection, component: "VFREEBUSY", method: "REQUEST", allowed: []strictACEvaluationKey{aggregate, strictSchedulingPrivilegeKey(freebusy)}})
	}
	for index := range cells {
		allowed := map[strictACEvaluationKey]bool{}
		for _, key := range cells[index].allowed {
			allowed[key] = true
		}
		for _, key := range strictSchedulingPrivilegeApplicable(cells[index].collection) {
			if !allowed[key] {
				cells[index].unrelated = append(cells[index].unrelated, key)
			}
		}
	}
	return cells
}

func strictSchedulingPrivilegeProfiles() []strictSchedulingPrivilegeProfile {
	var profiles []strictSchedulingPrivilegeProfile
	for _, cell := range strictSchedulingPrivilegeCells() {
		for _, privilege := range cell.allowed {
			profiles = append(profiles, strictSchedulingPrivilegeProfile{cell: cell, privilege: privilege})
		}
	}
	return profiles
}

func strictSchedulingPrivilegeLabel(profile strictSchedulingPrivilegeProfile) string {
	return profile.cell.collection + " " + profile.cell.component + " " + profile.cell.method + " " + profile.privilege.local
}

func strictSchedulingPrivilegeRequired(f *discovery.Features) bool {
	return f.HasACL && f.Requires("calendar-access", "acl") && inboxRequired(f) && outboxRequired(f)
}

func strictSchedulingPrivilegeMatrixRequired(f *discovery.Features) bool {
	return strictSchedulingPrivilegeRequired(f) && strictDefaultCalendarRequired(f) && f.HasSecondUser && len(f.CalendarUserAddresses) > 0
}

func strictSchedulingPrivilegeExpectStatus(t *harness.T, label string, response *client.Response, codes ...int) bool {
	for _, code := range codes {
		if response.Status == code {
			return true
		}
	}
	t.Errorf("%s: status %d, want %v", label, response.Status, codes)
	return false
}

func strictSchedulingPrivilegeResponse(t *harness.T, cl *client.Client, response *client.Response, path, label string) (*strictXMLNode, error) {
	if response.Status == 403 || response.Status == 404 || response.Status == 405 || response.Status == 501 {
		return nil, strictACEvaluationSkipf("%s returned HTTP %d", label, response.Status)
	}
	if response.Status != 207 {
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

func strictSchedulingPrivilegeReadSupported(ctx context.Context, t *harness.T, cl *client.Client, path, label string) (*strictACEvaluationTree, error) {
	response, err := cl.Do(ctx, client.Request{Method: "PROPFIND", Path: strictDefaultCalendarRequestPath(path), Body: dav.PropfindBody(false, "<D:supported-privilege-set/>"), Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	target, err := strictSchedulingPrivilegeResponse(t, cl, response, path, label)
	if err != nil {
		return nil, err
	}
	property, _, err := strictACEvaluationRequireProperty(target, davNamespace, "supported-privilege-set", 200)
	if err != nil {
		return nil, err
	}
	tree, err := strictACEvaluationParseTree(property)
	if err != nil {
		return nil, strictACEvaluationFail(t, label, err)
	}
	return tree, nil
}

func strictSchedulingPrivilegeSameSet(a, b []strictACEvaluationKey) bool {
	if len(a) != len(b) {
		return false
	}
	counts := map[strictACEvaluationKey]int{}
	for _, key := range a {
		counts[key]++
	}
	for _, key := range b {
		counts[key]--
		if counts[key] < 0 {
			return false
		}
	}
	for _, count := range counts {
		if count != 0 {
			return false
		}
	}
	return true
}

func strictSchedulingPrivilegeValidateTree(tree *strictACEvaluationTree, collection string) error {
	all := strictSchedulingPrivilegeDAVKey("all")
	allEntry := tree.nodes[all]
	if allEntry == nil {
		return fmt.Errorf("DAV:all is missing")
	}
	present := map[strictACEvaluationKey]bool{}
	for _, branchCollection := range []string{"inbox", "outbox"} {
		branch := strictSchedulingPrivilegeBranch(branchCollection)
		entry := tree.nodes[branch]
		if entry == nil {
			if branchCollection == collection {
				return fmt.Errorf("applicable %s is missing", branch.local)
			}
			continue
		}
		present[branch] = true
		if entry.abstract {
			return fmt.Errorf("%s is abstract", branch.local)
		}
		children := strictSchedulingPrivilegeChildren(branchCollection)
		if !strictSchedulingPrivilegeSameSet(entry.children, children) {
			return fmt.Errorf("%s children = %v, want exactly %v", branch.local, entry.children, children)
		}
		for _, child := range children {
			childEntry := tree.nodes[child]
			if childEntry == nil {
				return fmt.Errorf("%s child %s is missing", branch.local, child.local)
			}
			if childEntry.abstract {
				return fmt.Errorf("%s is abstract", child.local)
			}
			if len(childEntry.children) != 0 {
				return fmt.Errorf("%s unexpectedly aggregates %v", child.local, childEntry.children)
			}
		}
		if !allEntry.closure[branch] {
			return fmt.Errorf("DAV:all does not contain %s", branch.local)
		}
	}
	var direct []strictACEvaluationKey
	for _, child := range allEntry.children {
		if child.space == caldavNamespace && strings.HasPrefix(child.local, "schedule-") || child.space == caldavNamespace && child.local == "schedule-query-freebusy" {
			direct = append(direct, child)
		}
	}
	var expected []strictACEvaluationKey
	for key := range present {
		expected = append(expected, key)
	}
	sort.Slice(expected, func(i, j int) bool { return expected[i].local < expected[j].local })
	sort.Slice(direct, func(i, j int) bool { return direct[i].local < direct[j].local })
	if !strictSchedulingPrivilegeSameSet(direct, expected) {
		return fmt.Errorf("DAV:all scheduling children = %v, want %v", direct, expected)
	}
	return nil
}

func strictSchedulingPrivilegeDiscoverEndpoint(ctx context.Context, t *harness.T, cl *client.Client, inbox, outbox, label string) error {
	for _, item := range []struct {
		path       string
		collection string
	}{{inbox, "inbox"}, {outbox, "outbox"}} {
		tree, err := strictSchedulingPrivilegeReadSupported(ctx, t, cl, item.path, label+" "+item.collection)
		if err != nil {
			return err
		}
		if err := strictSchedulingPrivilegeValidateTree(tree, item.collection); err != nil {
			t.Errorf("%s %s supported-privilege-set: %v", label, item.collection, err)
			return fmt.Errorf("%s %s supported-privilege-set: %v", label, item.collection, err)
		}
	}
	return nil
}

func strictSchedulingPrivilegeRunDiscovery(ctx context.Context, t *harness.T) error {
	return strictSchedulingPrivilegeDiscoverEndpoint(ctx, t, t.Client, t.Feats.ScheduleInboxURL, t.Feats.ScheduleOutboxURL, "19d.34d first user")
}

func registerStrictSchedulingPrivileges(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-scheduling-privileges",
		Cases: []harness.Case{
			{
				ID: strictSchedulingPrivilegeDiscoveryCaseID, Group: "strict-scheduling-privileges", Kind: harness.Positive,
				Requires: []string{"calendar-access", "acl"}, RequiresFunc: strictSchedulingPrivilegeRequired,
				Run: strictSchedulingPrivilegeRunDiscovery,
			},
			{
				ID: strictSchedulingPrivilegeMatrixCaseID, Group: "strict-scheduling-privileges", Kind: harness.Positive,
				Requires: []string{"calendar-access", "acl"}, RequiresFunc: strictSchedulingPrivilegeMatrixRequired,
				Run: strictSchedulingPrivilegeRunMatrix,
			},
		},
	})
}
