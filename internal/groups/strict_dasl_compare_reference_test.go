package groups

import (
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"testing"

	"caldavtest/internal/client"
	"caldavtest/internal/config"
)

func strictDASLCompareReferenceRuntime(t *testing.T, name string) *strictDASLCompareRuntime {
	t.Helper()
	for _, spec := range strictDASLCompareSpecs() {
		if spec.name != name {
			continue
		}
		runtime := &strictDASLCompareRuntime{spec: spec, root: "/dav/" + name + "/", paths: map[string]string{}, values: map[string]map[string]strictDASLValue{}}
		for _, fixture := range spec.fixtures {
			runtime.paths[fixture.name] = runtime.root + fixture.name + ".txt"
			runtime.values[fixture.name] = map[string]strictDASLValue{}
			for _, local := range spec.properties {
				raw, ok := fixture.properties[local]
				if !ok {
					runtime.values[fixture.name][local] = strictDASLValue{status: http.StatusNotFound}
					continue
				}
				node, err := strictParseXML([]byte(raw))
				if err != nil {
					t.Fatal(err)
				}
				runtime.values[fixture.name][local] = strictDASLValue{status: http.StatusOK, node: node}
			}
		}
		return runtime
	}
	t.Fatalf("unknown fixture group %q", name)
	return nil
}

func strictDASLCompareReferenceNames(runtime *strictDASLCompareRuntime, set map[string]bool) []string {
	var names []string
	for name, path := range runtime.paths {
		if set[path] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

func strictDASLCompareReferenceProbes(t *testing.T, runtime *strictDASLCompareRuntime, probes []strictDASLCompareProbe, want map[string][]string) {
	t.Helper()
	if len(probes) != len(want) {
		t.Fatalf("got %d probes, want %d", len(probes), len(want))
	}
	seen := map[string]bool{}
	for _, probe := range probes {
		expected, ok := want[probe.label]
		if !ok {
			t.Errorf("unexpected probe %q", probe.label)
			continue
		}
		seen[probe.label] = true
		actual := strictDASLCompareReferenceNames(runtime, probe.want)
		sort.Strings(expected)
		if !reflect.DeepEqual(actual, expected) {
			t.Errorf("%s result = %v, want %v", probe.label, actual, expected)
		}
	}
	for label := range want {
		if !seen[label] {
			t.Errorf("missing probe %q", label)
		}
	}
}

func TestStrictDASLCompareReferenceTruthTables(t *testing.T) {
	values := []strictDASLCompareTruth{strictDASLCompareTrue, strictDASLCompareFalse, strictDASLCompareUnknown}
	andWant := map[[2]int]strictDASLCompareTruth{
		{0, 0}: strictDASLCompareTrue, {0, 1}: strictDASLCompareFalse, {0, 2}: strictDASLCompareUnknown,
		{1, 0}: strictDASLCompareFalse, {1, 1}: strictDASLCompareFalse, {1, 2}: strictDASLCompareFalse,
		{2, 0}: strictDASLCompareUnknown, {2, 1}: strictDASLCompareFalse, {2, 2}: strictDASLCompareUnknown,
	}
	orWant := map[[2]int]strictDASLCompareTruth{
		{0, 0}: strictDASLCompareTrue, {0, 1}: strictDASLCompareTrue, {0, 2}: strictDASLCompareTrue,
		{1, 0}: strictDASLCompareTrue, {1, 1}: strictDASLCompareFalse, {1, 2}: strictDASLCompareUnknown,
		{2, 0}: strictDASLCompareTrue, {2, 1}: strictDASLCompareUnknown, {2, 2}: strictDASLCompareUnknown,
	}
	notWant := []strictDASLCompareTruth{strictDASLCompareFalse, strictDASLCompareTrue, strictDASLCompareUnknown}
	for leftIndex, left := range values {
		if actual := strictDASLCompareNot(left); actual != notWant[leftIndex] {
			t.Errorf("not(%d) = %d, want %d", left, actual, notWant[leftIndex])
		}
		if actual := strictDASLCompareNot(strictDASLCompareNot(left)); actual != left {
			t.Errorf("double not(%d) = %d", left, actual)
		}
		for rightIndex, right := range values {
			key := [2]int{leftIndex, rightIndex}
			if actual := strictDASLCompareAnd(left, right); actual != andWant[key] {
				t.Errorf("and(%d, %d) = %d, want %d", left, right, actual, andWant[key])
			}
			if actual := strictDASLCompareOr(left, right); actual != orWant[key] {
				t.Errorf("or(%d, %d) = %d, want %d", left, right, actual, orWant[key])
			}
		}
	}
}

func TestStrictDASLCompareReferenceResultSets(t *testing.T) {
	comparisons := strictDASLCompareReferenceRuntime(t, "comparisons")
	comparisonProbes, err := strictDASLCompareComparisonProbes(comparisons)
	if err != nil {
		t.Fatal(err)
	}
	strictDASLCompareReferenceProbes(t, comparisons, comparisonProbes, map[string][]string{
		"comparisons eq beta":     {"beta"},
		"comparisons lt beta":     {"alpha", "empty"},
		"comparisons lte beta":    {"alpha", "beta", "empty"},
		"comparisons gt beta":     {"gamma"},
		"comparisons gte beta":    {"beta", "gamma"},
		"comparisons eq empty":    {"empty"},
		"comparisons not eq beta": {"alpha", "empty", "gamma"},
	})
	logic := strictDASLCompareReferenceRuntime(t, "logic")
	strictDASLCompareReferenceProbes(t, logic, strictDASLCompareLogicProbes(logic), map[string][]string{
		"logic left control":    {"TF", "TT", "TU"},
		"logic right control":   {"FT", "TT", "UT"},
		"logic and":             {"TT"},
		"logic or":              {"FT", "TF", "TT", "TU", "UT"},
		"logic not left":        {"FF", "FT", "FU"},
		"logic not and":         {"FF", "FT", "FU", "TF", "UF"},
		"logic not or":          {"FF"},
		"logic double not left": {"TF", "TT", "TU"},
	})
	typed := strictDASLCompareReferenceRuntime(t, "typed")
	strictDASLCompareReferenceProbes(t, typed, strictDASLCompareTypedProbes(typed), map[string][]string{
		"typed literal control":   {"three"},
		"typed integer lt":        {"neg", "one"},
		"typed integer gt":        {"ten"},
		"typed integer not lt":    {"ten", "three"},
		"typed boolean eq":        {"one", "three"},
		"typed dateTime eq":       {"neg", "one"},
		"typed default string eq": {"one"},
	})
}

func TestStrictDASLCompareReferenceNullOrdering(t *testing.T) {
	runtime := strictDASLCompareReferenceRuntime(t, "ordering")
	run := &strictDASLCompareRun{schema: strictDASLSchema{properties: []strictDASLProperty{{anyOther: true, sortable: true}}}}
	probes := strictDASLCompareOrderingProbes(run, runtime)
	strictDASLCompareReferenceProbes(t, runtime, probes, map[string][]string{
		"ordering is-defined":            {"alpha", "beta", "empty"},
		"ordering not is-defined":        {"null"},
		"ordering NULL empty alpha beta": {"alpha", "beta", "empty", "null"},
	})
	wantOrder := []string{runtime.paths["null"], runtime.paths["empty"], runtime.paths["alpha"], runtime.paths["beta"]}
	if !reflect.DeepEqual(probes[2].order, wantOrder) {
		t.Fatalf("NULL/empty order = %v, want %v", probes[2].order, wantOrder)
	}
}

func TestStrictDASLCompareReferenceWildcards(t *testing.T) {
	for _, test := range []struct {
		value   string
		pattern string
		want    bool
	}{
		{value: "", pattern: "%", want: true},
		{value: "abc", pattern: "%", want: true},
		{value: "é", pattern: "_", want: true},
		{value: "é", pattern: "_", want: false},
		{value: "", pattern: "_", want: false},
		{value: "ab", pattern: "_", want: false},
		{value: "aba", pattern: "a_a", want: true},
		{value: "aa", pattern: "a_a", want: false},
		{value: "a%c", pattern: `a\%c`, want: true},
		{value: "abc", pattern: `a\%c`, want: false},
		{value: "a_c", pattern: `a\_c`, want: true},
		{value: "abc", pattern: `a\_c`, want: false},
		{value: `a\c`, pattern: `a\\c`, want: true},
		{value: "abc", pattern: `a\\c`, want: false},
		{value: "aéc", pattern: "a_c", want: true},
		{value: "aéc", pattern: "a_c", want: false},
		{value: `\`, pattern: `\\`, want: true},
	} {
		actual, err := strictDASLCompareWildcard(test.value, test.pattern)
		if err != nil || actual != test.want {
			t.Errorf("wildcard(%q, %q) = %v, %v; want %v", test.value, test.pattern, actual, err, test.want)
		}
	}
	for _, pattern := range []string{`\`, `\a`, `abc\`} {
		if _, err := strictDASLCompareWildcard("abc", pattern); err == nil {
			t.Errorf("invalid escape %q was accepted", pattern)
		}
	}
}

func TestStrictDASLCompareReferenceLanguages(t *testing.T) {
	for _, test := range []struct {
		language string
		literal  string
		want     bool
	}{
		{language: "en", literal: "en", want: true},
		{language: "en-US", literal: "en", want: true},
		{language: "EN-latn-US", literal: "en", want: true},
		{language: "enough", literal: "en", want: false},
		{language: "en", literal: "en-US", want: false},
		{language: "en-US", literal: "EN", want: true},
		{language: "fr", literal: "en", want: false},
		{language: "", literal: "en", want: false},
		{language: "en", literal: "", want: false},
	} {
		if actual := strictDASLCompareLanguageMatch(test.language, test.literal); actual != test.want {
			t.Errorf("language-matches(%q, %q) = %v, want %v", test.language, test.literal, actual, test.want)
		}
	}
	runtime := strictDASLCompareReferenceRuntime(t, "languages")
	definedWant := map[string][]string{
		"language-defined[3]":     {"en", "enLatn", "enUS", "enough", "fr"},
		"language-not-defined[3]": {"plain"},
	}
	defined, err := strictDASLCompareLanguageDefinedProbes(runtime, strictDASLOperator{name: strictPrincipalSearchProperty{space: davNamespace, local: "language-defined"}, operands: []string{"operand-property"}}, 3)
	if err != nil {
		t.Fatal(err)
	}
	strictDASLCompareReferenceProbes(t, runtime, defined, definedWant)
	matchWant := map[string][]string{
		`language-matches[4] "en" negate=false`:    {"en", "enLatn", "enUS"},
		`language-matches[4] "EN" negate=false`:    {"en", "enLatn", "enUS"},
		`language-matches[4] "en-US" negate=false`: {"enUS"},
		`language-matches[4] "en" negate=true`:     {"enough", "fr", "plain"},
		`language-matches[5] "en" negate=false`:    {"en", "enLatn", "enUS"},
		`language-matches[5] "EN" negate=false`:    {"en", "enLatn", "enUS"},
		`language-matches[5] "en-US" negate=false`: {"enUS"},
		`language-matches[5] "en" negate=true`:     {"enough", "fr", "plain"},
	}
	var matches []strictDASLCompareProbe
	for index, operand := range []string{"operand-literal", "operand-typed-literal"} {
		operatorIndex := index + 4
		generated, err := strictDASLCompareLanguageMatchProbes(runtime, strictDASLOperator{name: strictPrincipalSearchProperty{space: davNamespace, local: "language-matches"}, operands: []string{"operand-property", operand}}, operatorIndex)
		if err != nil {
			t.Fatal(err)
		}
		matches = append(matches, generated...)
	}
	strictDASLCompareReferenceProbes(t, runtime, matches, matchWant)
}

func TestStrictDASLCompareReferenceOptionalResultSets(t *testing.T) {
	patterns := strictDASLCompareReferenceRuntime(t, "patterns")
	patternWant := map[string][]string{
		`like[0] "alpha%"`: {"alpha", "alphabet"},
		`like[0] "a_a"`:    {"aba", "aca"},
		`like[0] "a\\%c"`:  {"percent"},
		`like[0] "a\\_c"`:  {"underscore"},
		`like[0] "a\\\\c"`: {"backslash"},
		`like[0] "%"`:      {"aa", "aba", "abc", "aca", "alpha", "alphabet", "backslash", "percent", "underscore"},
		`like[1] "alpha%"`: {"alpha", "alphabet"},
		`like[1] "a_a"`:    {"aba", "aca"},
		`like[1] "a\\%c"`:  {"percent"},
		`like[1] "a\\_c"`:  {"underscore"},
		`like[1] "a\\\\c"`: {"backslash"},
		`like[1] "%"`:      {"aa", "aba", "abc", "aca", "alpha", "alphabet", "backslash", "percent", "underscore"},
	}
	var patternProbes []strictDASLCompareProbe
	for index, operand := range []string{"operand-literal", "operand-typed-literal"} {
		generated, err := strictDASLComparePatternProbes(patterns, strictDASLOperator{name: strictPrincipalSearchProperty{space: davNamespace, local: "like"}, operands: []string{"operand-property", operand}}, index)
		if err != nil {
			t.Fatal(err)
		}
		patternProbes = append(patternProbes, generated...)
	}
	strictDASLCompareReferenceProbes(t, patterns, patternProbes, patternWant)
	contents := strictDASLCompareReferenceRuntime(t, "contents")
	contains, err := strictDASLCompareContainsProbes(contents, strictDASLOperator{name: strictPrincipalSearchProperty{space: davNamespace, local: "contains"}, allowPCData: true}, 2)
	if err != nil {
		t.Fatal(err)
	}
	strictDASLCompareReferenceProbes(t, contents, contains, map[string][]string{
		`contains[2] "alphaUniqueToken"`: {"c1"},
		`contains[2] "common"`:           {"c1", "c2", "c3"},
	})
}

func TestStrictDASLCompareReferenceRequestXML(t *testing.T) {
	probe := strictDASLCompareProbe{
		root: "/dav/root/", where: strictDASLCompareFilesWhere(`<D:eq>` + strictDASLComparePropertyXML("text") + `<D:literal>beta</D:literal></D:eq>`),
		orderby: `<D:order>` + strictDASLComparePropertyXML("order") + `<D:ascending/></D:order>`, includeVersions: true,
	}
	root, err := strictParseXML(strictDASLCompareBody(probe))
	if err != nil {
		t.Fatal(err)
	}
	basic := strictXMLFirst(root, davNamespace, "basicsearch")
	scope := strictXMLFirst(strictXMLFirst(basic, davNamespace, "from"), davNamespace, "scope")
	if strictXMLFirst(scope, davNamespace, "include-versions") == nil || strictXMLText(strictXMLFirst(scope, davNamespace, "depth")) != "1" {
		t.Fatalf("invalid scope XML: %s", strictDASLCompareBody(probe))
	}
	order := strictXMLFirst(basic, davNamespace, "orderby")
	if strictXMLFirst(order, davNamespace, "order") == nil || strictXMLFirst(strictXMLFirst(order, davNamespace, "order"), davNamespace, "ascending") == nil {
		t.Fatalf("invalid orderby XML: %s", strictDASLCompareBody(probe))
	}
	integer, err := strictParseXML([]byte(strictDASLCompareTypedOperand("edits", "integer", "3")))
	if err != nil {
		t.Fatal(err)
	}
	if actual := strictXMLAttr(integer, strictDASLXMLSchemaInstance, "type"); actual != "xs:integer" {
		t.Fatalf("integer xsi:type = %q", actual)
	}
	def, err := strictParseXML([]byte(strictDASLCompareTypedOperand("text", "", "beta")))
	if err != nil {
		t.Fatal(err)
	}
	if actual := strictXMLAttr(def, strictDASLXMLSchemaInstance, "type"); actual != "" {
		t.Fatalf("default string unexpectedly has xsi:type %q", actual)
	}
}

func strictDASLCompareReferenceResponse(t *testing.T, body string, probe strictDASLCompareProbe) (strictDASLCompareResult, error) {
	t.Helper()
	cl, err := client.New(config.ClientConfig{Server: "http://example.test", User: "alice", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	response := &client.Response{Status: http.StatusMultiStatus, Body: []byte(body), URL: &url.URL{Scheme: "http", Host: "example.test", Path: probe.root}}
	return strictDASLCompareParseResponse(cl, response, probe)
}

func strictDASLCompareReferenceResponseXML(href, score string, collection bool) string {
	resourceType := "<D:resourcetype/>"
	if collection {
		resourceType = "<D:resourcetype><D:collection/></D:resourcetype>"
	}
	scoreXML := ""
	if score != "" {
		scoreXML = "<D:score>" + score + "</D:score>"
	}
	return `<D:response><D:href>` + href + `</D:href><D:propstat><D:prop>` + resourceType + `</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat>` + scoreXML + `</D:response>`
}

func TestStrictDASLCompareReferenceResponseValidation(t *testing.T) {
	probe := strictDASLCompareProbe{root: "/dav/", contains: true}
	valid := `<D:multistatus xmlns:D="DAV:">` + strictDASLCompareReferenceResponseXML("/dav/a.txt", "0", false) + strictDASLCompareReferenceResponseXML("/dav/b.txt", "10000", false) + `</D:multistatus>`
	result, err := strictDASLCompareReferenceResponse(t, valid, probe)
	if err != nil || len(result.responses) != 2 || result.scoreMissing != 0 {
		t.Fatalf("valid response = %+v, %v", result, err)
	}
	missingScore := `<D:multistatus xmlns:D="DAV:">` + strictDASLCompareReferenceResponseXML("/dav/a.txt", "", false) + `</D:multistatus>`
	result, err = strictDASLCompareReferenceResponse(t, missingScore, probe)
	if err != nil || result.scoreMissing != 1 {
		t.Fatalf("missing score = %+v, %v; want one SHOULD note", result, err)
	}
	for _, score := range []string{"-1", "10001", "abc"} {
		body := `<D:multistatus xmlns:D="DAV:">` + strictDASLCompareReferenceResponseXML("/dav/a.txt", score, false) + `</D:multistatus>`
		if _, err := strictDASLCompareReferenceResponse(t, body, probe); err == nil || !strings.Contains(err.Error(), "invalid score") {
			t.Errorf("score %q error = %v", score, err)
		}
	}
	for _, test := range []struct {
		name string
		body string
		want string
	}{
		{name: "duplicate", body: `<D:multistatus xmlns:D="DAV:">` + strictDASLCompareReferenceResponseXML("/dav/a.txt", "", false) + strictDASLCompareReferenceResponseXML("/dav/a.txt", "", false) + `</D:multistatus>`, want: "duplicate href"},
		{name: "missing-propstat", body: `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/a.txt</D:href></D:response></D:multistatus>`, want: "SEARCH response"},
		{name: "collection", body: `<D:multistatus xmlns:D="DAV:">` + strictDASLCompareReferenceResponseXML("/dav/a.txt", "", true) + `</D:multistatus>`, want: "collection resourcetype"},
		{name: "cross-origin", body: `<D:multistatus xmlns:D="DAV:">` + strictDASLCompareReferenceResponseXML("http://other.example/a.txt", "", false) + `</D:multistatus>`, want: "cross-origin"},
		{name: "wrong-root", body: `<D:response xmlns:D="DAV:"/>`, want: "DAV:multistatus"},
		{name: "malformed", body: `<D:multistatus xmlns:D="DAV:">`, want: "XML"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := strictDASLCompareReferenceResponse(t, test.body, probe); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want substring %q", err, test.want)
			}
		})
	}
	truncated := `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response></D:multistatus>`
	result, err = strictDASLCompareReferenceResponse(t, truncated, probe)
	if err != nil || !result.truncated {
		t.Fatalf("root truncation = %+v, %v", result, err)
	}
	nonRoot := `<D:multistatus xmlns:D="DAV:"><D:response><D:href>/dav/a.txt</D:href><D:status>HTTP/1.1 507 Insufficient Storage</D:status></D:response></D:multistatus>`
	if _, err := strictDASLCompareReferenceResponse(t, nonRoot, probe); err == nil || !strings.Contains(err.Error(), "unexpected response-level status") {
		t.Fatalf("non-root truncation error = %v", err)
	}
}
