package groups

import (
	"strings"
	"testing"

	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictSchedulingPrivilegeTestEntry(space, local string, children ...string) string {
	prefix := "D"
	if space == caldavNamespace {
		prefix = "C"
	}
	return `<D:supported-privilege><D:privilege><` + prefix + `:` + local + `/></D:privilege><D:description xml:lang="en">` + local + `</D:description>` + strings.Join(children, "") + `</D:supported-privilege>`
}

func strictSchedulingPrivilegeTestTree(t *testing.T, collection string, both bool, mutate func(*strictACEvaluationTree)) *strictACEvaluationTree {
	t.Helper()
	writeChildren := strictSchedulingPrivilegeTestEntry(davNamespace, "bind") + strictSchedulingPrivilegeTestEntry(davNamespace, "unbind") + strictSchedulingPrivilegeTestEntry(davNamespace, "write-properties") + strictSchedulingPrivilegeTestEntry(davNamespace, "write-content")
	write := strictSchedulingPrivilegeTestEntry(davNamespace, "write", writeChildren)
	branches := ""
	for _, item := range []struct {
		collection string
		branch     string
		children   []string
	}{{"inbox", "schedule-deliver", []string{"schedule-deliver-invite", "schedule-deliver-reply", "schedule-query-freebusy"}}, {"outbox", "schedule-send", []string{"schedule-send-invite", "schedule-send-reply", "schedule-send-freebusy"}}} {
		if item.collection != collection && !both {
			continue
		}
		children := ""
		for _, child := range item.children {
			children += strictSchedulingPrivilegeTestEntry(caldavNamespace, child)
		}
		branches += strictSchedulingPrivilegeTestEntry(caldavNamespace, item.branch, children)
	}
	all := strictSchedulingPrivilegeTestEntry(davNamespace, "all", strictSchedulingPrivilegeTestEntry(davNamespace, "read"), strictSchedulingPrivilegeTestEntry(davNamespace, "read-current-user-privilege-set"), write, branches)
	root, err := strictParseXML([]byte(`<D:supported-privilege-set xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:caldav">` + all + `</D:supported-privilege-set>`))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := strictACEvaluationParseTree(root)
	if err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		mutate(tree)
	}
	return tree
}

func TestStrictSchedulingPrivilegeMatrixModel(t *testing.T) {
	cells := strictSchedulingPrivilegeCells()
	profiles := strictSchedulingPrivilegeProfiles()
	if len(cells) != 18 || len(profiles) != 36 {
		t.Fatalf("cells/profiles = %d/%d, want 18/36", len(cells), len(profiles))
	}
	seenCells := map[string]bool{}
	seenProfiles := map[string]bool{}
	for _, cell := range cells {
		key := cell.collection + " " + cell.component + " " + cell.method
		if seenCells[key] {
			t.Errorf("duplicate cell %s", key)
		}
		seenCells[key] = true
		if len(cell.allowed) != 2 || len(cell.unrelated) != 2 {
			t.Errorf("%s allowed/unrelated = %d/%d, want 2/2", key, len(cell.allowed), len(cell.unrelated))
		}
		for _, allowed := range cell.allowed {
			for _, unrelated := range cell.unrelated {
				if allowed == unrelated {
					t.Errorf("%s allows and rejects %s", key, allowed.local)
				}
			}
		}
	}
	for _, profile := range profiles {
		key := strictSchedulingPrivilegeLabel(profile)
		if seenProfiles[key] {
			t.Errorf("duplicate profile %s", key)
		}
		seenProfiles[key] = true
	}
	reduced := 0
	for _, profile := range profiles {
		if profile.cell.component == "VTODO" || profile.cell.component == "VFREEBUSY" || profile.cell.component == "VEVENT" && profile.cell.method == "ADD" {
			reduced++
		}
	}
	if reduced != 24 || len(profiles)-reduced != 12 {
		t.Fatalf("combined reduced/ran = %d/%d, want 24/12", reduced, len(profiles)-reduced)
	}
}

func TestStrictSchedulingPrivilegeTreeValidation(t *testing.T) {
	for _, collection := range []string{"inbox", "outbox"} {
		tree := strictSchedulingPrivilegeTestTree(t, collection, false, nil)
		if err := strictSchedulingPrivilegeValidateTree(tree, collection); err != nil {
			t.Errorf("%s applicable tree: %v", collection, err)
		}
		other := "outbox"
		if collection == "outbox" {
			other = "inbox"
		}
		if err := strictSchedulingPrivilegeValidateTree(tree, other); err == nil {
			t.Errorf("%s tree accepted as %s applicable tree", collection, other)
		}
		both := strictSchedulingPrivilegeTestTree(t, collection, true, nil)
		if err := strictSchedulingPrivilegeValidateTree(both, collection); err != nil {
			t.Errorf("%s dual-branch tree: %v", collection, err)
		}
	}
	for _, test := range []struct {
		name   string
		mutate func(*strictACEvaluationTree)
	}{
		{name: "abstract leaf", mutate: func(tree *strictACEvaluationTree) {
			tree.nodes[strictSchedulingPrivilegeKey("schedule-deliver-invite")].abstract = true
		}},
		{name: "missing leaf", mutate: func(tree *strictACEvaluationTree) {
			delete(tree.nodes, strictSchedulingPrivilegeKey("schedule-deliver-reply"))
		}},
		{name: "extra child", mutate: func(tree *strictACEvaluationTree) {
			tree.nodes[strictSchedulingPrivilegeKey("schedule-deliver")].children = append(tree.nodes[strictSchedulingPrivilegeKey("schedule-deliver")].children, strictSchedulingPrivilegeKey("schedule-send-invite"))
		}},
		{name: "all omits branch", mutate: func(tree *strictACEvaluationTree) {
			all := tree.nodes[strictSchedulingPrivilegeDAVKey("all")]
			all.children = nil
			delete(all.closure, strictSchedulingPrivilegeKey("schedule-deliver"))
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			tree := strictSchedulingPrivilegeTestTree(t, "inbox", true, test.mutate)
			if err := strictSchedulingPrivilegeValidateTree(tree, "inbox"); err == nil {
				t.Fatal("invalid tree passed")
			}
		})
	}
}

func TestStrictSchedulingPrivilegeExpectedCurrent(t *testing.T) {
	tree := strictSchedulingPrivilegeTestTree(t, "inbox", false, nil)
	baseline := map[strictACEvaluationKey]bool{
		strictSchedulingPrivilegeDAVKey("read"):                true,
		strictSchedulingPrivilegeKey("schedule-deliver-reply"): true,
	}
	grants := []strictACEvaluationKey{strictSchedulingPrivilegeDAVKey("read"), strictSchedulingPrivilegeDAVKey("read-current-user-privilege-set"), strictSchedulingPrivilegeKey("schedule-deliver-invite")}
	got := strictSchedulingPrivilegeExpectedCurrent(baseline, tree, grants, true)
	want := map[strictACEvaluationKey]bool{
		strictSchedulingPrivilegeDAVKey("read"):                            true,
		strictSchedulingPrivilegeDAVKey("read-current-user-privilege-set"): true,
		strictSchedulingPrivilegeKey("schedule-deliver-invite"):            true,
	}
	if !strictSchedulingPrivilegeSameSet(strictACEvaluationSortedKeys(got), strictACEvaluationSortedKeys(want)) {
		t.Fatalf("current = %v, want %v", strictACEvaluationSortedKeys(got), strictACEvaluationSortedKeys(want))
	}
}

func strictSchedulingPrivilegeFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens: map[string]bool{"calendar-access": true, "acl": true}, HasACL: true, HasCalendar: true,
		CalendarHomeSet: []string{"/calendars/alice/"}, CalendarHome: "/calendars/alice/", ScheduleInboxURL: "/inbox/alice/", ScheduleOutboxURL: "/outbox/alice/",
		CalendarUserAddresses: []string{"mailto:alice@example.test"}, HasSecondUser: true,
	}
}

func TestStrictSchedulingPrivilegeRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerStrictSchedulingPrivileges(runner)
	found := map[string]bool{}
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictSchedulingPrivilegeDiscoveryCaseID && registered.ID != strictSchedulingPrivilegeMatrixCaseID {
				continue
			}
			found[registered.ID] = true
			if registered.Group != "strict-scheduling-privileges" || registered.Kind != harness.Positive || registered.Run == nil || registered.RequiresFunc == nil {
				t.Fatalf("unexpected registration %+v", registered)
			}
			if !registered.RequiresFunc(strictSchedulingPrivilegeFeatures()) {
				t.Errorf("%s rejected complete features", registered.ID)
			}
			withoutSecond := strictSchedulingPrivilegeFeatures()
			withoutSecond.HasSecondUser = false
			got := registered.RequiresFunc(withoutSecond)
			want := registered.ID == strictSchedulingPrivilegeDiscoveryCaseID
			if got != want {
				t.Errorf("%s without second user = %v, want %v", registered.ID, got, want)
			}
		}
	}
	if len(found) != 2 {
		t.Fatalf("registered cases = %v, want two", found)
	}
}
