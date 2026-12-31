package groups

import (
	"encoding/xml"
	"errors"
	"reflect"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictDASLScopeReferenceNode(collection bool) *strictXMLNode {
	node := &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "resourcetype"}}
	if collection {
		node.Children = []*strictXMLNode{{Name: xml.Name{Space: davNamespace, Local: "collection"}}}
	}
	return node
}

func TestStrictDASLScopeHREFReference(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.com/dav/root"})
	if err != nil {
		t.Fatal(err)
	}
	root := "/dav/root"
	nested := "/dav/root/child-collection/nested.txt"
	absolute, err := strictDASLScopeAbsoluteHref(cl, nested)
	if err != nil || absolute != "http://example.com/dav/root/child-collection/nested.txt" {
		t.Fatalf("absolute href = %q, %v", absolute, err)
	}
	for _, test := range []struct {
		request string
		target  string
		want    string
	}{
		{request: root, target: root, want: "root"},
		{request: root, target: nested, want: "root/child-collection/nested.txt"},
		{request: "/root", target: "/root", want: "root"},
	} {
		relative, err := strictDASLScopeRelativeHref(test.request, test.target)
		if err != nil || relative != test.want {
			t.Errorf("relative href for %q to %q = %q, %v, want %q", test.request, test.target, relative, err, test.want)
			continue
		}
		if err := strictDASLScopeValidateHref(cl, test.request, relative, test.target); err != nil {
			t.Errorf("validate relative href %q: %v", relative, err)
		}
	}
	if err := strictDASLScopeValidateHref(cl, root, absolute, nested); err != nil {
		t.Errorf("validate absolute href: %v", err)
	}
	if _, err := strictDASLScopeRelativeHref(root, "/other/target"); err == nil {
		t.Error("out-of-directory relative target was accepted")
	}
	if err := strictDASLScopeValidateHref(cl, root, "http://other.invalid/dav/root", root); !errors.Is(err, fixtures.ErrUnsupported) {
		t.Errorf("cross-origin scope error = %v, want ErrUnsupported", err)
	}
}

func TestStrictDASLScopeMatrixReference(t *testing.T) {
	cl, err := client.New(config.ClientConfig{Server: "http://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	root := "/dav/root"
	childCollection := root + "/child-collection"
	childFile := root + "/child.txt"
	nested := childCollection + "/nested.txt"
	deepCollection := childCollection + "/deep-collection"
	deepFile := deepCollection + "/deep.txt"
	fixturesOut := []strictDASLScopeFixture{
		{path: root, depth: 0, collection: true},
		{path: childCollection, depth: 1, collection: true},
		{path: childFile, depth: 1, collection: false},
		{path: nested, depth: 2, collection: false},
		{path: deepCollection, depth: 2, collection: true},
		{path: deepFile, depth: 3, collection: false},
	}
	baseline := map[string]strictDASLScopeBaseline{}
	for _, fixture := range fixturesOut {
		baseline[fixture.path] = strictDASLScopeBaseline{node: strictDASLScopeReferenceNode(fixture.collection), collection: fixture.collection}
	}
	probes, err := strictDASLScopeProbes(cl, root, nested, fixturesOut, baseline)
	if err != nil {
		t.Fatal(err)
	}
	if len(probes) != 24 {
		t.Fatalf("probes = %d, want 24", len(probes))
	}
	rootCollections := map[string]map[string]bool{
		"0":        {root: true},
		"1":        {root: true, childCollection: true},
		"infinity": {root: true, childCollection: true, deepCollection: true},
	}
	rootNonCollections := map[string]map[string]bool{
		"0":        {},
		"1":        {childFile: true},
		"infinity": {childFile: true, nested: true, deepFile: true},
	}
	absolute, relative, collections, nonCollections := 0, 0, 0, 0
	depths := map[string]int{}
	for _, probe := range probes {
		depth := "0"
		if strings.Contains(probe.label, " depth 1 ") {
			depth = "1"
		} else if strings.Contains(probe.label, " depth infinity ") {
			depth = "infinity"
		}
		depths[depth]++
		isCollections := !strings.HasSuffix(probe.label, " non-collections")
		target := root
		if strings.Contains(probe.label, "target "+nested+" ") {
			target = nested
		}
		want := map[string]bool{}
		if target == nested {
			if !isCollections {
				want[nested] = true
			}
		} else if isCollections {
			want = rootCollections[depth]
		} else {
			want = rootNonCollections[depth]
		}
		if !reflect.DeepEqual(probe.want, want) {
			t.Errorf("%s want = %v, want %v", probe.label, probe.want, want)
		}
		if probe.requestPath != root || probe.depth != depth || probe.where != strictDASLScopeWhere(isCollections) {
			t.Errorf("unexpected probe structure: %+v", probe)
		}
		if isCollections {
			collections++
		} else {
			nonCollections++
		}
		if strings.Contains(probe.label, " absolute ") {
			absolute++
			wantHref, err := strictDASLScopeAbsoluteHref(cl, target)
			if err != nil || probe.scopeHref != wantHref {
				t.Errorf("%s href = %q, want %q, err = %v", probe.label, probe.scopeHref, wantHref, err)
			}
		} else {
			relative++
			wantHref, err := strictDASLScopeRelativeHref(root, target)
			if err != nil || probe.scopeHref != wantHref {
				t.Errorf("%s href = %q, want %q, err = %v", probe.label, probe.scopeHref, wantHref, err)
			}
		}
	}
	if absolute != 12 || relative != 12 || collections != 12 || nonCollections != 12 {
		t.Errorf("matrix forms = %d/%d filters = %d/%d", absolute, relative, collections, nonCollections)
	}
	for _, depth := range []string{"0", "1", "infinity"} {
		if depths[depth] != 8 {
			t.Errorf("depth %s cells = %d, want 8", depth, depths[depth])
		}
	}
}

func TestStrictDASLScopeBodyReference(t *testing.T) {
	probe := strictDASLScopeProbe{scopeHref: "/dav/root?a=1&b=2", depth: "infinity", where: strictDASLScopeWhere(false)}
	root, err := strictParseXML(strictDASLScopeBody(probe))
	if err != nil {
		t.Fatal(err)
	}
	basic := strictXMLFirst(root, davNamespace, "basicsearch")
	from := strictXMLFirst(basic, davNamespace, "from")
	scope := strictXMLFirst(from, davNamespace, "scope")
	if href := strictXMLText(strictXMLFirst(scope, davNamespace, "href")); href != probe.scopeHref {
		t.Errorf("href = %q, want %q", href, probe.scopeHref)
	}
	if depth := strictXMLText(strictXMLFirst(scope, davNamespace, "depth")); depth != "infinity" {
		t.Errorf("depth = %q", depth)
	}
	selectNode := strictXMLFirst(basic, davNamespace, "select")
	prop := strictXMLFirst(selectNode, davNamespace, "prop")
	if strictXMLFirst(prop, davNamespace, "resourcetype") == nil {
		t.Error("select omitted resourcetype")
	}
	where := strictXMLFirst(basic, davNamespace, "where")
	if strictXMLFirst(where, davNamespace, "not") == nil {
		t.Error("non-collection where omitted not")
	}
	if strictDASLScopeDepthValue("0") != 0 || strictDASLScopeDepthValue("1") != 1 || strictDASLScopeDepthValue("infinity") <= 3 {
		t.Error("depth values do not represent 0, 1, and unbounded progeny")
	}
}

func TestStrictDASLScopeRegistrationReference(t *testing.T) {
	runner := harness.New(harness.Options{})
	Register(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictDASLScopeCaseID {
				continue
			}
			found++
			if group.Name != "strict-dasl" || registered.Group != "strict-dasl" || registered.Kind != harness.Positive || registered.Run == nil {
				t.Fatalf("unexpected registration group = %s case = %+v", group.Name, registered)
			}
			features := strictDASLScopeFeatures()
			if !registered.RequiresFunc(features) || !features.Requires(registered.Requires...) {
				t.Fatal("complete DASL features did not satisfy the registration gate")
			}
			withoutToken := strictDASLScopeFeatures()
			withoutToken.DAVTokens = map[string]bool{}
			if withoutToken.Requires(registered.Requires...) {
				t.Fatal("registration gate accepted a missing basicsearch token")
			}
			withoutDASL := strictDASLScopeFeatures()
			withoutDASL.HasDASL = false
			if registered.RequiresFunc(withoutDASL) {
				t.Fatal("registration gate accepted HasDASL=false")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19f.6 cases, want exactly one", found)
	}
}
