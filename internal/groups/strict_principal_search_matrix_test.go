package groups

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

func strictPrincipalSearchMatrixFeatures() *discovery.Features {
	return &discovery.Features{
		DAVTokens:            map[string]bool{"acl": true},
		HasACL:               true,
		CurrentPrincipal:     "/principals/alice/",
		PrincipalCollections: []string{"/principals/", "/directory/"},
	}
}

func runStrictPrincipalSearchMatrixCase(t *testing.T, fake *strictPrincipalSearchMatrixFake, features *discovery.Features) harness.Result {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	cl, err := client.New(config.ClientConfig{Server: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	runner := harness.New(harness.Options{
		Client: cl, Features: features, Results: &harness.Results{}, Seed: 73,
		FixturePrefixes: []string{"/principals/"}, Timeout: 30 * time.Second,
	})
	registerACL(runner)
	results := runner.RunSelected(context.Background(), []string{strictPrincipalSearchMatrixCaseID}).Snapshot()
	if len(results) != 1 {
		t.Fatalf("got %d results, want one", len(results))
	}
	return results[0]
}

func TestStrictPrincipalSearchMatrixCompliantDefault(t *testing.T) {
	fake := newStrictPrincipalSearchMatrixFake("")
	result := runStrictPrincipalSearchMatrixCase(t, fake, strictPrincipalSearchMatrixFeatures())
	strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusPass, "exact AND, apply-to, requested-return, mixed-segment", 130, 87, 35, 8)
}

func TestStrictPrincipalSearchMatrixCompliantVariants(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		total    int
		propfind int
		report   int
		patch    int
	}{
		{name: "absolute-hrefs", fault: "absolute-hrefs", detail: "exact AND", total: 130, propfind: 87, report: 35, patch: 8},
		{name: "substring-fold", fault: "substring-fold", detail: "exact AND", total: 130, propfind: 87, report: 35, patch: 8},
		{name: "return-403", fault: "return-403", detail: "private was reported with propstat 403", total: 130, propfind: 87, report: 35, patch: 8},
		{name: "no-apply-to", fault: "no-apply-to", detail: "reduced coverage: no accessible principal-collection-set", total: 121, propfind: 87, report: 26, patch: 8},
		{name: "no-mixed", fault: "no-mixed", detail: "reduced coverage: no writable searchable property preserved four", total: 103, propfind: 72, report: 23, patch: 8},
		{name: "unknown-apply-to", fault: "unknown-apply-to", detail: "reduced coverage: apply-to collection /unknown was not among the discovered principal collections", total: 119, propfind: 85, report: 26, patch: 8},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalSearchMatrixFake(test.fault)
			result := runStrictPrincipalSearchMatrixCase(t, fake, strictPrincipalSearchMatrixFeatures())
			strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusPass, test.detail, test.total, test.propfind, test.report, test.patch)
		})
	}
}

func TestStrictPrincipalSearchMatrixSkip(t *testing.T) {
	for _, test := range []struct {
		name     string
		fault    string
		detail   string
		total    int
		propfind int
		report   int
		patch    int
	}{
		{name: "one-property", fault: "one-property", detail: "fewer than two discovered searchable properties", total: 15, propfind: 11, report: 2, patch: 2},
		{name: "probe-refused", fault: "probe-refused", detail: "fewer than two discovered searchable properties", total: 16, propfind: 12, report: 2, patch: 2},
		{name: "normalized-probe", fault: "normalized-probe", detail: "fewer than two discovered searchable properties", total: 22, propfind: 16, report: 2, patch: 4},
		{name: "hidden-member", fault: "hidden-member", detail: "inaccessible", total: 28, propfind: 22, report: 2, patch: 4},
		{name: "enumeration-refused", fault: "enumeration-refused", detail: "returned HTTP 403", total: 3, propfind: 1, report: 2, patch: 0},
		{name: "enumeration-omit-target", fault: "enumeration-omit-target", detail: "omitted its target response", total: 3, propfind: 1, report: 2, patch: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalSearchMatrixFake(test.fault)
			result := runStrictPrincipalSearchMatrixCase(t, fake, strictPrincipalSearchMatrixFeatures())
			strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusSkip, test.detail, test.total, test.propfind, test.report, test.patch)
		})
	}
	for _, test := range []struct {
		name     string
		features *discovery.Features
	}{
		{name: "no-acl", features: &discovery.Features{DAVTokens: map[string]bool{}, CurrentPrincipal: "/principals/alice/", PrincipalCollections: []string{"/principals/"}}},
		{name: "no-current-principal", features: &discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, PrincipalCollections: []string{"/principals/"}}},
		{name: "no-collections", features: &discovery.Features{DAVTokens: map[string]bool{"acl": true}, HasACL: true, CurrentPrincipal: "/principals/alice/"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fake := newStrictPrincipalSearchMatrixFake("")
			result := runStrictPrincipalSearchMatrixCase(t, fake, test.features)
			strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusSkip, "not advertised", 0, 0, 0, 0)
		})
	}
}

func TestStrictPrincipalSearchMatrixErrors(t *testing.T) {
	for _, test := range []struct {
		fault    string
		detail   string
		total    int
		propfind int
		report   int
		patch    int
	}{
		{fault: "enumeration-malformed", detail: "character data outside the XML root", total: 3, propfind: 1, report: 2, patch: 0},
		{fault: "after-capture-refused", detail: "post-profile baseline capture failed", total: 30, propfind: 21, report: 5, patch: 4},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPrincipalSearchMatrixFake(test.fault)
			result := runStrictPrincipalSearchMatrixCase(t, fake, strictPrincipalSearchMatrixFeatures())
			strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusError, test.detail, test.total, test.propfind, test.report, test.patch)
		})
	}
}

func TestStrictPrincipalSearchMatrixTargetedFailures(t *testing.T) {
	for _, test := range []struct {
		fault    string
		detail   string
		total    int
		propfind int
		report   int
		patch    int
	}{
		{fault: "or-and", detail: "response href set differs", total: 39, propfind: 28, report: 7, patch: 4},
		{fault: "mixed-concat", detail: "response href set differs", total: 113, propfind: 81, report: 24, patch: 8},
		{fault: "apply-to-ignore", detail: "response href set differs", total: 84, propfind: 61, report: 16, patch: 7},
		{fault: "unsupported-match", detail: "response href set differs", total: 47, propfind: 34, report: 9, patch: 4},
		{fault: "missing-match", detail: "response href set differs", total: 29, propfind: 22, report: 3, patch: 4},
		{fault: "extra-nonmatch", detail: "response href set differs", total: 29, propfind: 22, report: 3, patch: 4},
		{fault: "duplicate-response", detail: "duplicate response href", total: 29, propfind: 22, report: 3, patch: 4},
		{fault: "cross-origin", detail: "cross-origin or non-HTTP principal search href", total: 29, propfind: 22, report: 3, patch: 4},
		{fault: "malformed", detail: "character data outside the XML root", total: 29, propfind: 22, report: 3, patch: 4},
		{fault: "wrong-root", detail: "response root is not DAV:multistatus", total: 29, propfind: 22, report: 3, patch: 4},
		{fault: "status-500", detail: "returned HTTP 500, want 207", total: 29, propfind: 22, report: 3, patch: 4},
		{fault: "omit-return", detail: "propstat count = 0", total: 100, propfind: 70, report: 23, patch: 7},
		{fault: "wrong-return", detail: "differs from its PROPFIND baseline", total: 100, propfind: 70, report: 23, patch: 7},
		{fault: "wrong-return-status", detail: "differs from its PROPFIND baseline", total: 100, propfind: 70, report: 23, patch: 7},
		{fault: "return-200-private", detail: "returned propstat 200, want 403 or 404", total: 100, propfind: 70, report: 23, patch: 7},
		{fault: "report-mutation", detail: "changed discovered membership, resources, or property baselines", total: 31, propfind: 22, report: 5, patch: 4},
		{fault: "probe-mutation", detail: "mutated the property", total: 15, propfind: 11, report: 2, patch: 2},
		{fault: "restore-refused", detail: "fixture restoration", total: 136, propfind: 91, report: 35, patch: 10},
	} {
		t.Run(test.fault, func(t *testing.T) {
			fake := newStrictPrincipalSearchMatrixFake(test.fault)
			result := runStrictPrincipalSearchMatrixCase(t, fake, strictPrincipalSearchMatrixFeatures())
			if test.fault == "restore-refused" {
				if result.Status != harness.StatusFail || !strings.Contains(result.Detail, test.detail) {
					t.Fatalf("status = %s, detail = %s, want FAIL substring %q", result.Status, result.Detail, test.detail)
				}
				fake.mu.Lock()
				fake.values = strictPrincipalSearchFakeCloneValues(fake.baseline)
				fake.mu.Unlock()
			}
			strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusFail, test.detail, test.total, test.propfind, test.report, test.patch)
		})
	}
}

func TestStrictPrincipalSearchMatrixDuplicateCollections(t *testing.T) {
	fake := newStrictPrincipalSearchMatrixFake("")
	features := strictPrincipalSearchMatrixFeatures()
	features.PrincipalCollections = []string{"/principals/", "/principals/", "/directory/", "/directory/"}
	result := runStrictPrincipalSearchMatrixCase(t, fake, features)
	strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusPass, "exact AND", 130, 87, 35, 8)
}

func TestStrictPrincipalSearchMatrixRegistration(t *testing.T) {
	runner := harness.New(harness.Options{})
	registerACL(runner)
	found := 0
	for _, group := range runner.Groups() {
		for _, registered := range group.Cases {
			if registered.ID != strictPrincipalSearchMatrixCaseID {
				continue
			}
			found++
			if group.Name != "acl" || registered.Group != "acl" || registered.Kind != harness.Positive || registered.Run == nil {
				t.Fatalf("unexpected registration: group=%s case=%+v", group.Name, registered)
			}
			if registered.RequiresFunc == nil || !registered.RequiresFunc(strictPrincipalSearchMatrixFeatures()) {
				t.Fatal("complete ACL features did not satisfy the registration gate")
			}
			withoutPrincipal := strictPrincipalSearchMatrixFeatures()
			withoutPrincipal.CurrentPrincipal = ""
			if registered.RequiresFunc(withoutPrincipal) {
				t.Fatal("registration gate accepted an empty current principal")
			}
			withoutCollections := strictPrincipalSearchMatrixFeatures()
			withoutCollections.PrincipalCollections = nil
			if registered.RequiresFunc(withoutCollections) {
				t.Fatal("registration gate accepted an empty principal collection set")
			}
		}
	}
	if found != 1 {
		t.Fatalf("registered %d 19c.3 cases, want exactly one", found)
	}
}

func TestStrictPrincipalSearchMatrixOrderedXMLReference(t *testing.T) {
	property := strictPrincipalSearchProperty{space: "urn:caldavtest:ordered", local: "alpha", prefix: "P"}
	root, err := strictPrincipalSearchMatrixParseXML([]byte(`<P:alpha xmlns:P="urn:caldavtest:ordered" xmlns:Q="urn:caldavtest:child">a<Q:x>b</Q:x><Q:y>c</Q:y>d</P:alpha>`))
	if err != nil {
		t.Fatal(err)
	}
	children := 0
	for _, content := range root.content {
		if content.child != nil {
			children++
		}
	}
	if children != 2 || !strictPrincipalSearchMatrixSegmentsEqual(strictPrincipalSearchMatrixSegments(root), []string{"a", "b", "c", "d"}) {
		t.Fatalf("children = %d, segments = %q", children, strictPrincipalSearchMatrixSegments(root))
	}
	resource := strictPrincipalSearchMatrixResource{properties: map[string]strictPrincipalSearchMatrixValue{
		strictPrincipalSearchMatrixPropertyKey(property): strictPrincipalSearchMatrixNewValue(200, root),
	}}
	collection := &strictPrincipalSearchMatrixCollection{properties: []strictPrincipalSearchProperty{property}}
	for _, match := range []string{"a", "b", "c", "d", "A"} {
		matched, err := strictPrincipalSearchMatrixPotentialMatch(resource, collection, []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{property}, match: match}})
		if err != nil || !matched {
			t.Errorf("independent segment %q matched = %v, err = %v", match, matched, err)
		}
	}
	for _, match := range []string{"ab", "bc", "cd", "ac", "abcd"} {
		matched, err := strictPrincipalSearchMatrixPotentialMatch(resource, collection, []strictPrincipalSearchCriterion{{properties: []strictPrincipalSearchProperty{property}, match: match}})
		if err != nil || matched {
			t.Errorf("concatenated or noncontiguous segment %q matched = %v, err = %v", match, matched, err)
		}
	}
	equivalent, err := strictPrincipalSearchMatrixParseXML([]byte(`<Z:alpha plain="v" xmlns:Z="urn:caldavtest:ordered" xmlns:Y="urn:caldavtest:child" Y:flag="1">a<Y:x>b</Y:x><Y:y>c</Y:y>d</Z:alpha>`))
	if err != nil {
		t.Fatal(err)
	}
	withAttribute, err := strictPrincipalSearchMatrixParseXML([]byte(`<P:alpha xmlns:P="urn:caldavtest:ordered" xmlns:Q="urn:caldavtest:child" Q:flag="1" plain="v">a<Q:x>b</Q:x><Q:y>c</Q:y>d</P:alpha>`))
	if err != nil {
		t.Fatal(err)
	}
	if strictPrincipalSearchMatrixNodesEqual(root, equivalent) {
		t.Fatal("nodes with different attributes compared equal")
	}
	if !strictPrincipalSearchMatrixNodesEqual(withAttribute, equivalent) {
		t.Fatal("expanded names and attribute order were not compared semantically")
	}
}

func TestStrictPrincipalSearchMatrixWire(t *testing.T) {
	fake := newStrictPrincipalSearchMatrixFake("")
	result := runStrictPrincipalSearchMatrixCase(t, fake, strictPrincipalSearchMatrixFeatures())
	strictPrincipalSearchMatrixCheck(t, fake, result, harness.StatusPass, "exact AND", 130, 87, 35, 8)
	fake.mu.Lock()
	requests := append([]strictPrincipalSearchMatrixFakeRequest(nil), fake.requests...)
	fake.mu.Unlock()
	discoveryReports, searchReports, andElements, withinProp, applyTo := 0, 0, 0, 0, 0
	returnProfiles, returnsTwo, returnsThree, unsupportedReports, patches := 0, 0, 0, 0, 0
	depthOnePaths := map[string]bool{}
	alphaKey := strictPrincipalSearchKey(strictPrincipalSearchFakeNS, "alpha")
	betaKey := strictPrincipalSearchKey(strictPrincipalSearchFakeNS, "beta")
	privateKey := strictPrincipalSearchKey("urn:caldavtest:inaccessible-return", "private")
	for _, request := range requests {
		root, err := strictPrincipalSearchFakeParse([]byte(request.body))
		if err != nil {
			t.Fatalf("%s %s body: %v", request.method, request.path, err)
		}
		switch request.method {
		case "PROPFIND":
			if request.depth != "0" && request.depth != "1" {
				t.Errorf("PROPFIND %s Depth = %q", request.path, request.depth)
			}
			if request.depth != "1" {
				continue
			}
			depthOnePaths[request.path] = true
			properties := strictPrincipalSearchFakePropertyNodes(strictPrincipalSearchFakeFirst(root, davNamespace, "prop"))
			if len(properties) != 3 {
				t.Errorf("recursive PROPFIND %s returned %d requested properties, want 3", request.path, len(properties))
				continue
			}
			keys := map[string]bool{}
			for _, property := range properties {
				keys[strictPrincipalSearchKey(property.space, property.local)] = true
			}
			for _, key := range []string{strictPrincipalSearchKey(davNamespace, "resourcetype"), alphaKey, betaKey} {
				if !keys[key] {
					t.Errorf("recursive PROPFIND %s omitted property %s", request.path, key)
				}
			}
		case "REPORT":
			if request.depth != "0" {
				t.Errorf("REPORT %s Depth = %q, want 0", request.path, request.depth)
			}
			switch root.name.Local {
			case "principal-search-property-set":
				discoveryReports++
			case "principal-property-search":
				searchReports++
				searches := strictPrincipalSearchFakeChildren(root, davNamespace, "property-search")
				if len(searches) == 0 {
					t.Errorf("search REPORT %s omitted property-search", request.path)
				}
				if len(searches) > 1 {
					andElements++
					if len(searches) != 2 {
						t.Errorf("search REPORT %s had %d property-search elements", request.path, len(searches))
					}
				}
				unsupported := false
				for _, search := range searches {
					if strictPrincipalSearchFakeText(strictPrincipalSearchFakeFirst(search, davNamespace, "match")) == "" {
						t.Errorf("search REPORT %s omitted match", request.path)
					}
					properties := strictPrincipalSearchFakePropertyNodes(strictPrincipalSearchFakeFirst(search, davNamespace, "prop"))
					if len(searches) > 1 && len(properties) != 1 {
						t.Errorf("AND-elements REPORT %s had %d properties in one criterion", request.path, len(properties))
					}
					if len(properties) > 1 {
						withinProp++
						if len(properties) != 2 || strictPrincipalSearchKey(properties[0].space, properties[0].local) != alphaKey || strictPrincipalSearchKey(properties[1].space, properties[1].local) != betaKey {
							t.Errorf("within-prop AND REPORT %s had unexpected properties %+v", request.path, properties)
						}
					}
					for _, property := range properties {
						if property.space == "urn:caldavtest:unsupported-principal-search" {
							unsupported = true
						}
					}
				}
				if unsupported {
					unsupportedReports++
				}
				if strictPrincipalSearchFakeFirst(root, davNamespace, "apply-to-principal-collection-set") != nil {
					applyTo++
				}
				returned := strictPrincipalSearchFakeChildren(root, davNamespace, "prop")
				if len(returned) != 0 {
					returnProfiles++
					if len(returned) != 1 {
						t.Errorf("search REPORT %s had %d return prop elements", request.path, len(returned))
						continue
					}
					properties := strictPrincipalSearchFakePropertyNodes(returned[0])
					keys := map[string]bool{}
					for _, property := range properties {
						keys[strictPrincipalSearchKey(property.space, property.local)] = true
					}
					switch len(properties) {
					case 2:
						returnsTwo++
						if !keys[alphaKey] || !keys[privateKey] {
							t.Errorf("mixed return REPORT %s had unexpected properties %+v", request.path, properties)
						}
					case 3:
						returnsThree++
						if !keys[alphaKey] || !keys[betaKey] || !keys[privateKey] {
							t.Errorf("requested-return REPORT %s had unexpected properties %+v", request.path, properties)
						}
					default:
						t.Errorf("search REPORT %s returned %d properties", request.path, len(properties))
					}
				}
			default:
				t.Errorf("unexpected REPORT root %s", root.name.Local)
			}
		case "PROPPATCH":
			patches++
			if request.path != "/principals/alice/" || root.name.Space != davNamespace || root.name.Local != "propertyupdate" {
				t.Errorf("unexpected PROPPATCH path=%s root=%s", request.path, root.name.Local)
			}
		default:
			t.Errorf("unexpected mutating or unsupported method %s", request.method)
		}
	}
	if discoveryReports != 2 || searchReports != 33 || andElements != 5 || withinProp != 3 || applyTo != 3 {
		t.Errorf("reports discovery=%d search=%d AND-elements=%d within-prop=%d apply-to=%d", discoveryReports, searchReports, andElements, withinProp, applyTo)
	}
	if returnProfiles != 5 || returnsTwo != 4 || returnsThree != 1 || unsupportedReports != 2 || patches != 8 {
		t.Errorf("returns total=%d two=%d three=%d unsupported=%d patches=%d", returnProfiles, returnsTwo, returnsThree, unsupportedReports, patches)
	}
	for _, path := range []string{"/principals/", "/nested/", "/directory/"} {
		if !depthOnePaths[path] {
			t.Errorf("recursive enumeration omitted %s", path)
		}
	}
}

func strictPrincipalSearchMatrixCheck(t *testing.T, fake *strictPrincipalSearchMatrixFake, result harness.Result, status harness.Status, detail string, total, propfind, report, patch int) {
	t.Helper()
	if result.Status != status || !strings.Contains(result.Detail, detail) {
		t.Fatalf("status = %s, detail = %s, want %s substring %q", result.Status, result.Detail, status, detail)
	}
	strictPrincipalSearchMatrixFakeClean(t, fake)
	gotTotal, gotPropfind, gotReport, gotPatch := strictPrincipalSearchMatrixFakeCounters(fake)
	if gotTotal != total || gotPropfind != propfind || gotReport != report || gotPatch != patch {
		t.Errorf("counters = %d/%d/%d/%d, want %d/%d/%d/%d", gotTotal, gotPropfind, gotReport, gotPatch, total, propfind, report, patch)
	}
}
