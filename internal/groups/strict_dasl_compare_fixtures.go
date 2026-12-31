package groups

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

func strictDASLCompareXML(local, value string) string {
	return `<X:` + local + ` xmlns:X="` + strictDASLCompareNamespace + `">` + xmlEsc(value) + `</X:` + local + `>`
}

func strictDASLCompareLanguageXML(local, language, value string) string {
	attribute := ""
	if language != "" {
		attribute = ` xml:lang="` + xmlEsc(language) + `"`
	}
	return `<X:` + local + ` xmlns:X="` + strictDASLCompareNamespace + `"` + attribute + `>` + xmlEsc(value) + `</X:` + local + `>`
}

func strictDASLCompareMixedXML(local string) string {
	return `<X:` + local + ` xmlns:X="` + strictDASLCompareNamespace + `">text<X:child/></X:` + local + `>`
}

func strictDASLCompareLogicXML(local string, state strictDASLCompareTruth) string {
	switch state {
	case strictDASLCompareTrue:
		return strictDASLCompareXML(local, "yes")
	case strictDASLCompareFalse:
		return strictDASLCompareXML(local, "no")
	default:
		return strictDASLCompareMixedXML(local)
	}
}

func strictDASLCompareSpecs() []strictDASLCompareGroup {
	logicStates := []struct {
		name        string
		left, right strictDASLCompareTruth
	}{
		{"TT", strictDASLCompareTrue, strictDASLCompareTrue},
		{"TF", strictDASLCompareTrue, strictDASLCompareFalse},
		{"TU", strictDASLCompareTrue, strictDASLCompareUnknown},
		{"FT", strictDASLCompareFalse, strictDASLCompareTrue},
		{"FF", strictDASLCompareFalse, strictDASLCompareFalse},
		{"FU", strictDASLCompareFalse, strictDASLCompareUnknown},
		{"UT", strictDASLCompareUnknown, strictDASLCompareTrue},
		{"UF", strictDASLCompareUnknown, strictDASLCompareFalse},
		{"UU", strictDASLCompareUnknown, strictDASLCompareUnknown},
	}
	logic := strictDASLCompareGroup{name: "logic", properties: []string{"left", "right"}}
	for _, state := range logicStates {
		logic.fixtures = append(logic.fixtures, strictDASLCompareFixture{
			name: state.name, body: state.name,
			properties: map[string]string{"left": strictDASLCompareLogicXML("left", state.left), "right": strictDASLCompareLogicXML("right", state.right)},
		})
	}
	return []strictDASLCompareGroup{
		{
			name: "comparisons", properties: []string{"text"},
			fixtures: []strictDASLCompareFixture{
				{name: "empty", body: "empty", properties: map[string]string{"text": strictDASLCompareXML("text", "")}},
				{name: "alpha", body: "alpha", properties: map[string]string{"text": strictDASLCompareXML("text", "alpha")}},
				{name: "beta", body: "beta", properties: map[string]string{"text": strictDASLCompareXML("text", "beta")}},
				{name: "gamma", body: "gamma", properties: map[string]string{"text": strictDASLCompareXML("text", "gamma")}},
			},
		},
		logic,
		{
			name: "ordering", properties: []string{"order"},
			fixtures: []strictDASLCompareFixture{
				{name: "null", body: "null", properties: map[string]string{}},
				{name: "empty", body: "empty", properties: map[string]string{"order": strictDASLCompareXML("order", "")}},
				{name: "alpha", body: "alpha", properties: map[string]string{"order": strictDASLCompareXML("order", "alpha")}},
				{name: "beta", body: "beta", properties: map[string]string{"order": strictDASLCompareXML("order", "beta")}},
			},
		},
		{
			name: "typed", properties: []string{"edits", "flag", "when", "text"},
			fixtures: []strictDASLCompareFixture{
				{name: "neg", body: "neg", properties: map[string]string{"edits": strictDASLCompareXML("edits", "-1"), "flag": strictDASLCompareXML("flag", "false"), "when": strictDASLCompareXML("when", "2024-01-01T00:00:00Z"), "text": strictDASLCompareXML("text", "alpha")}},
				{name: "one", body: "one", properties: map[string]string{"edits": strictDASLCompareXML("edits", "01"), "flag": strictDASLCompareXML("flag", "1"), "when": strictDASLCompareXML("when", "2023-12-31T19:00:00-05:00"), "text": strictDASLCompareXML("text", "beta")}},
				{name: "three", body: "three", properties: map[string]string{"edits": strictDASLCompareXML("edits", "3"), "flag": strictDASLCompareXML("flag", "true"), "when": strictDASLCompareXML("when", "2024-01-02T00:00:00Z"), "text": strictDASLCompareXML("text", "gamma")}},
				{name: "ten", body: "ten", properties: map[string]string{"edits": strictDASLCompareXML("edits", "10"), "flag": strictDASLCompareXML("flag", "0"), "when": strictDASLCompareXML("when", "invalid"), "text": strictDASLCompareXML("text", "delta")}},
				{name: "bad", body: "bad", properties: map[string]string{"edits": strictDASLCompareXML("edits", "test"), "flag": strictDASLCompareXML("flag", "yes"), "when": strictDASLCompareXML("when", "not-a-date"), "text": strictDASLCompareXML("text", "epsilon")}},
			},
		},
		{
			name: "patterns", properties: []string{"pattern"},
			fixtures: []strictDASLCompareFixture{
				{name: "alpha", body: "alpha", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "alpha")}},
				{name: "alphabet", body: "alphabet", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "alphabet")}},
				{name: "aba", body: "aba", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "aba")}},
				{name: "aca", body: "aca", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "aca")}},
				{name: "aa", body: "aa", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "aa")}},
				{name: "percent", body: "percent", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "a%c")}},
				{name: "abc", body: "abc", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "abc")}},
				{name: "underscore", body: "underscore", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", "a_c")}},
				{name: "backslash", body: "backslash", properties: map[string]string{"pattern": strictDASLCompareXML("pattern", `a\c`)}},
			},
		},
		{
			name: "languages", properties: []string{"label"},
			fixtures: []strictDASLCompareFixture{
				{name: "en", body: "en", properties: map[string]string{"label": strictDASLCompareLanguageXML("label", "en", "one")}},
				{name: "enUS", body: "enUS", properties: map[string]string{"label": strictDASLCompareLanguageXML("label", "en-US", "two")}},
				{name: "enLatn", body: "enLatn", properties: map[string]string{"label": strictDASLCompareLanguageXML("label", "EN-latn-US", "three")}},
				{name: "enough", body: "enough", properties: map[string]string{"label": strictDASLCompareLanguageXML("label", "enough", "four")}},
				{name: "fr", body: "fr", properties: map[string]string{"label": strictDASLCompareLanguageXML("label", "fr", "five")}},
				{name: "plain", body: "plain", properties: map[string]string{"label": strictDASLCompareLanguageXML("label", "", "six")}},
				{name: "missing", body: "missing", properties: map[string]string{}},
			},
		},
		{
			name: "contents",
			fixtures: []strictDASLCompareFixture{
				{name: "c1", body: "common alphaUniqueToken", properties: map[string]string{}},
				{name: "c2", body: "common betaUniqueToken", properties: map[string]string{}},
				{name: "c3", body: "common gammaUniqueToken", properties: map[string]string{}},
			},
		},
		{
			name: "versions",
			fixtures: []strictDASLCompareFixture{
				{name: "target", body: "v1", properties: map[string]string{}},
				{name: "plain", body: "plain", properties: map[string]string{}},
			},
		},
	}
}

func strictDASLComparePatch(ctx context.Context, t *harness.T, path, propertyXML string) error {
	response, err := t.Fixtures.Request(ctx, "PROPPATCH", path, dav.PropPatchSetBody(propertyXML), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	if response.Status != http.StatusMultiStatus {
		if response.Status >= 400 && response.Status <= 499 {
			return fmt.Errorf("19f.8a PROPPATCH %s returned HTTP %d: %w", path, response.Status, fixtures.ErrUnsupported)
		}
		return fmt.Errorf("19f.8a PROPPATCH %s returned HTTP %d", path, response.Status)
	}
	target, err := strictDASLSingleResponse(t.Client, response, path)
	if err != nil {
		return err
	}
	expected, err := strictParseXML([]byte(propertyXML))
	if err != nil {
		return err
	}
	property := strictDASLProperty{name: strictPrincipalSearchProperty{space: expected.Name.Space, local: expected.Name.Local, prefix: "X"}}
	value, err := strictDASLResponseValue(target, property)
	if err != nil {
		return err
	}
	if value.status >= 400 && value.status <= 499 {
		return fmt.Errorf("19f.8a PROPPATCH %s property returned HTTP %d: %w", path, value.status, fixtures.ErrUnsupported)
	}
	if value.status != http.StatusOK {
		return fmt.Errorf("19f.8a PROPPATCH %s property returned HTTP %d", path, value.status)
	}
	return nil
}

func strictDASLCompareSetupGroup(ctx context.Context, t *harness.T, parent string, spec strictDASLCompareGroup) (*strictDASLCompareRuntime, error) {
	root := strings.TrimSuffix(parent, "/") + "/" + spec.name
	if err := t.Fixtures.MKCOL(ctx, root); err != nil {
		return nil, err
	}
	runtime := &strictDASLCompareRuntime{spec: spec, root: strictDASLPath(root), paths: map[string]string{}, values: map[string]map[string]strictDASLValue{}}
	for _, fixture := range spec.fixtures {
		path := root + "/" + fixture.name + ".txt"
		if err := putText(ctx, t, path, fixture.body); err != nil {
			return nil, err
		}
		for _, propertyXML := range fixture.properties {
			if err := strictDASLComparePatch(ctx, t, path, propertyXML); err != nil {
				return nil, err
			}
		}
		runtime.paths[fixture.name] = strictDASLPath(path)
	}
	for _, fixture := range spec.fixtures {
		path := runtime.paths[fixture.name]
		props := []string{"<D:resourcetype/>"}
		for _, local := range spec.properties {
			props = append(props, `<X:`+local+` xmlns:X="`+strictDASLCompareNamespace+`"/>`)
		}
		response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, props...), map[string]string{"Depth": "0"})
		if err != nil {
			return nil, err
		}
		if response.Status != http.StatusMultiStatus {
			return nil, fmt.Errorf("19f.8a baseline PROPFIND %s returned HTTP %d", path, response.Status)
		}
		target, err := strictDASLSingleResponse(t.Client, response, path)
		if err != nil {
			return nil, err
		}
		runtime.values[fixture.name] = map[string]strictDASLValue{}
		for _, local := range spec.properties {
			property := strictDASLCompareProperty(local)
			value, err := strictDASLResponseValue(target, property)
			raw, defined := fixture.properties[local]
			if !defined {
				if err != nil || value.status >= 200 && value.status <= 299 {
					return nil, fmt.Errorf("19f.8a fixture %s property %s is not demonstrably NULL", path, local)
				}
				runtime.values[fixture.name][local] = value
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("19f.8a baseline %s %s: %w", path, local, err)
			}
			expected, err := strictParseXML([]byte(raw))
			if err != nil {
				return nil, err
			}
			if value.status != http.StatusOK || value.node == nil || !strictNotificationXMLEqual(value.node, expected) {
				return nil, fmt.Errorf("19f.8a baseline %s %s changed its patched value", path, local)
			}
			runtime.values[fixture.name][local] = value
		}
	}
	return runtime, nil
}

func strictDASLCompareSet(runtime *strictDASLCompareRuntime, names ...string) map[string]bool {
	result := map[string]bool{}
	for _, name := range names {
		result[runtime.paths[name]] = true
	}
	return result
}

func strictDASLCompareAllSet(runtime *strictDASLCompareRuntime) map[string]bool {
	result := map[string]bool{}
	for _, path := range runtime.paths {
		result[path] = true
	}
	return result
}

func strictDASLCompareSimpleText(value strictDASLValue) (string, bool) {
	if value.status != http.StatusOK || value.node == nil || len(value.node.Children) != 0 {
		return "", false
	}
	return strictXMLText(value.node), true
}

func strictDASLCompareOpResult(operator string, comparison int) bool {
	switch operator {
	case "eq":
		return comparison == 0
	case "lt":
		return comparison < 0
	case "lte":
		return comparison <= 0
	case "gt":
		return comparison > 0
	case "gte":
		return comparison >= 0
	default:
		return false
	}
}

func strictDASLCompareComparisonProbes(runtime *strictDASLCompareRuntime) ([]strictDASLCompareProbe, error) {
	var probes []strictDASLCompareProbe
	property := strictDASLCompareProperty("text")
	for _, operator := range []string{"eq", "lt", "lte", "gt", "gte"} {
		want := map[string]bool{}
		for _, fixture := range runtime.spec.fixtures {
			value, ok := strictDASLCompareSimpleText(runtime.values[fixture.name]["text"])
			if !ok {
				return nil, fmt.Errorf("19f.8a comparison fixture %s is not simple text", fixture.name)
			}
			comparison, ok := strictDASLCompare(property, value, "beta")
			if ok && strictDASLCompareOpResult(operator, comparison) {
				want[runtime.paths[fixture.name]] = true
			}
		}
		where := `<D:` + operator + `>` + strictDASLComparePropertyXML("text") + `<D:literal>beta</D:literal></D:` + operator + `>`
		probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: "comparisons " + operator + " beta", root: runtime.root, where: strictDASLCompareFilesWhere(where), want: want})
	}
	for _, probe := range []struct {
		label string
		where string
		want  map[string]bool
	}{
		{label: "comparisons eq empty", where: `<D:eq>` + strictDASLComparePropertyXML("text") + `<D:literal></D:literal></D:eq>`, want: strictDASLCompareSet(runtime, "empty")},
		{label: "comparisons not eq beta", where: `<D:not><D:eq>` + strictDASLComparePropertyXML("text") + `<D:literal>beta</D:literal></D:eq></D:not>`, want: strictDASLCompareSet(runtime, "empty", "alpha", "gamma")},
	} {
		probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: probe.label, root: runtime.root, where: strictDASLCompareFilesWhere(probe.where), want: probe.want})
	}
	return probes, nil
}

func strictDASLCompareLogicState(runtime *strictDASLCompareRuntime, fixture, local string) strictDASLCompareTruth {
	value := runtime.values[fixture][local]
	if value.status != http.StatusOK || value.node == nil {
		return strictDASLCompareUnknown
	}
	if len(value.node.Children) != 0 {
		return strictDASLCompareUnknown
	}
	if strictXMLText(value.node) == "yes" {
		return strictDASLCompareTrue
	}
	return strictDASLCompareFalse
}

func strictDASLCompareLogicOperand(local string) string {
	return `<D:eq>` + strictDASLComparePropertyXML(local) + `<D:literal>yes</D:literal></D:eq>`
}

func strictDASLCompareLogicProbes(runtime *strictDASLCompareRuntime) []strictDASLCompareProbe {
	operandLeft := strictDASLCompareLogicOperand("left")
	operandRight := strictDASLCompareLogicOperand("right")
	queries := []struct {
		label  string
		where  string
		result func(strictDASLCompareTruth, strictDASLCompareTruth) strictDASLCompareTruth
	}{
		{label: "logic left control", where: operandLeft, result: func(left, _ strictDASLCompareTruth) strictDASLCompareTruth { return left }},
		{label: "logic right control", where: operandRight, result: func(_, right strictDASLCompareTruth) strictDASLCompareTruth { return right }},
		{label: "logic and", where: `<D:and>` + operandLeft + operandRight + `</D:and>`, result: strictDASLCompareAnd},
		{label: "logic or", where: `<D:or>` + operandLeft + operandRight + `</D:or>`, result: strictDASLCompareOr},
		{label: "logic not left", where: `<D:not>` + operandLeft + `</D:not>`, result: func(left, _ strictDASLCompareTruth) strictDASLCompareTruth { return strictDASLCompareNot(left) }},
		{label: "logic not and", where: `<D:not><D:and>` + operandLeft + operandRight + `</D:and></D:not>`, result: func(left, right strictDASLCompareTruth) strictDASLCompareTruth {
			return strictDASLCompareNot(strictDASLCompareAnd(left, right))
		}},
		{label: "logic not or", where: `<D:not><D:or>` + operandLeft + operandRight + `</D:or></D:not>`, result: func(left, right strictDASLCompareTruth) strictDASLCompareTruth {
			return strictDASLCompareNot(strictDASLCompareOr(left, right))
		}},
		{label: "logic double not left", where: `<D:not><D:not>` + operandLeft + `</D:not></D:not>`, result: func(left, _ strictDASLCompareTruth) strictDASLCompareTruth {
			return strictDASLCompareNot(strictDASLCompareNot(left))
		}},
	}
	var probes []strictDASLCompareProbe
	for _, query := range queries {
		want := map[string]bool{}
		for _, fixture := range runtime.spec.fixtures {
			left := strictDASLCompareLogicState(runtime, fixture.name, "left")
			right := strictDASLCompareLogicState(runtime, fixture.name, "right")
			if query.result(left, right) == strictDASLCompareTrue {
				want[runtime.paths[fixture.name]] = true
			}
		}
		probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: query.label, root: runtime.root, where: strictDASLCompareFilesWhere(query.where), want: want})
	}
	return probes
}

func strictDASLCompareOrderingProbes(run *strictDASLCompareRun, runtime *strictDASLCompareRuntime) []strictDASLCompareProbe {
	defined := strictDASLCompareSet(runtime, "empty", "alpha", "beta")
	isDefined := `<D:is-defined>` + strictDASLComparePropertyXML("order") + `</D:is-defined>`
	probes := []strictDASLCompareProbe{
		{group: runtime.spec.name, label: "ordering is-defined", root: runtime.root, where: strictDASLCompareFilesWhere(isDefined), want: defined},
		{group: runtime.spec.name, label: "ordering not is-defined", root: runtime.root, where: strictDASLCompareFilesWhere(`<D:not>` + isDefined + `</D:not>`), want: strictDASLCompareSet(runtime, "null")},
	}
	if !strictDASLCompareAnyOther(run.schema, "sortable") {
		run.reduce("any-other-property is not advertised sortable; NULL/empty orderby cell reduced")
		return probes
	}
	order := []string{runtime.paths["null"], runtime.paths["empty"], runtime.paths["alpha"], runtime.paths["beta"]}
	orderby := `<D:order>` + strictDASLComparePropertyXML("order") + `<D:ascending/></D:order>`
	probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: "ordering NULL empty alpha beta", root: runtime.root, where: strictDASLCompareFilesWhere(""), orderby: orderby, want: strictDASLCompareAllSet(runtime), order: order})
	return probes
}

func strictDASLCompareTypedProperty(local, datatype string) strictDASLProperty {
	property := strictDASLCompareProperty(local)
	if datatype != "" {
		property.datatype = &strictXMLNode{Name: xml.Name{Space: davNamespace, Local: "datatype"}, Children: []*strictXMLNode{{Name: xml.Name{Space: strictDASLXMLSchema, Local: datatype}}}}
	}
	return property
}

func strictDASLCompareTypedOperand(local, datatype, value string) string {
	property := strictDASLCompareTypedProperty(local, datatype)
	if datatype != "" {
		return strictDASLTypedLiteral(property, value)
	}
	return `<D:typed-literal xmlns:D="DAV:" xmlns:xsi="` + strictDASLXMLSchemaInstance + `" xmlns:xs="` + strictDASLXMLSchema + `">` + xmlEsc(value) + `</D:typed-literal>`
}

func strictDASLCompareTypedProbes(runtime *strictDASLCompareRuntime) []strictDASLCompareProbe {
	controlWant := map[string]bool{}
	for _, fixture := range runtime.spec.fixtures {
		if value, ok := strictDASLCompareSimpleText(runtime.values[fixture.name]["edits"]); ok && value == "3" {
			controlWant[runtime.paths[fixture.name]] = true
		}
	}
	probes := []strictDASLCompareProbe{{group: runtime.spec.name, label: "typed literal control", root: runtime.root, where: strictDASLCompareFilesWhere(`<D:eq>` + strictDASLComparePropertyXML("edits") + `<D:literal>3</D:literal></D:eq>`), want: controlWant}}
	for _, probe := range []struct {
		label    string
		local    string
		datatype string
		operator string
		literal  string
		negate   bool
	}{
		{label: "typed integer lt", local: "edits", datatype: "integer", operator: "lt", literal: "3"},
		{label: "typed integer gt", local: "edits", datatype: "integer", operator: "gt", literal: "3"},
		{label: "typed integer not lt", local: "edits", datatype: "integer", operator: "lt", literal: "3", negate: true},
		{label: "typed boolean eq", local: "flag", datatype: "boolean", operator: "eq", literal: "true"},
		{label: "typed dateTime eq", local: "when", datatype: "dateTime", operator: "eq", literal: "2024-01-01T00:00:00Z"},
		{label: "typed default string eq", local: "text", operator: "eq", literal: "beta"},
	} {
		property := strictDASLCompareTypedProperty(probe.local, probe.datatype)
		want := map[string]bool{}
		for _, fixture := range runtime.spec.fixtures {
			value, ok := strictDASLCompareSimpleText(runtime.values[fixture.name][probe.local])
			if !ok {
				continue
			}
			comparison, comparable := strictDASLCompare(property, value, probe.literal)
			if !comparable {
				continue
			}
			matched := strictDASLCompareOpResult(probe.operator, comparison)
			if probe.negate {
				matched = !matched
			}
			if matched {
				want[runtime.paths[fixture.name]] = true
			}
		}
		where := `<D:` + probe.operator + `>` + strictDASLComparePropertyXML(probe.local) + strictDASLCompareTypedOperand(probe.local, probe.datatype, probe.literal) + `</D:` + probe.operator + `>`
		if probe.negate {
			where = `<D:not>` + where + `</D:not>`
		}
		probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: probe.label, root: runtime.root, where: strictDASLCompareFilesWhere(where), want: want, optional: true})
	}
	return probes
}

func strictDASLCompareMandatoryProbes(run *strictDASLCompareRun) ([]strictDASLCompareProbe, error) {
	var probes []strictDASLCompareProbe
	comparison, err := strictDASLCompareComparisonProbes(run.groups["comparisons"])
	if err != nil {
		return nil, err
	}
	probes = append(probes, comparison...)
	probes = append(probes, strictDASLCompareLogicProbes(run.groups["logic"])...)
	probes = append(probes, strictDASLCompareOrderingProbes(run, run.groups["ordering"])...)
	probes = append(probes, strictDASLCompareTypedProbes(run.groups["typed"])...)
	return probes, nil
}

func strictDASLCompareRunCase(ctx context.Context, t *harness.T) (runErr error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	original := strictLiveMembers(ctx, t, home, "19f.8a original home")
	if original == nil {
		return fmt.Errorf("19f.8a original home is unavailable")
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	run := &strictDASLCompareRun{t: t, groups: map[string]*strictDASLCompareRuntime{}}
	sentinel := t.Fixtures.HomePath(home, "strict-dasl-compare-sentinel.txt")
	sentinelBody := "strict-dasl-compare-sentinel"
	sentinelCreated := false
	defer func() {
		if sentinelCreated {
			response, err := t.Fixtures.GET(cleanupCtx, sentinel)
			if err != nil {
				t.Errorf("19f.8a sentinel GET: %v", err)
			} else if response.Status != http.StatusOK || string(response.Body) != sentinelBody {
				t.Errorf("19f.8a unrelated sentinel changed: HTTP %d body %q", response.Status, response.Body)
			}
		}
		if errs := t.Fixtures.Cleanup(cleanupCtx); len(errs) != 0 && runErr == nil {
			runErr = fmt.Errorf("19f.8a explicit cleanup: %v", errs)
		}
		if err := strictDASLCompareCleanupVersion(cleanupCtx, t, run.version); err != nil {
			t.Errorf("19f.8a version cleanup: %v", err)
			if runErr == nil {
				runErr = err
			}
		}
		if members := strictLiveMembers(cleanupCtx, t, home, "19f.8a restored home"); !strictHrefSetEqual(members, original) {
			t.Errorf("19f.8a restored home members = %v, want original %v", members, original)
		}
	}()
	if err := putText(ctx, t, sentinel, sentinelBody); err != nil {
		return err
	}
	sentinelCreated = true
	root := mkDavCol(ctx, t, "strict-dasl-compare")
	schema, supported, err := strictDASLDiscover(ctx, t, root)
	if err != nil {
		return strictDASLCompareReduceError(err)
	}
	if !supported {
		return harness.NotApplicablef("19f.8a query schema discovery is unavailable for the custom-property matrix")
	}
	if !strictDASLCompareAnyOther(schema, "searchable") {
		return harness.NotApplicablef("19f.8a any-other-property is not advertised searchable")
	}
	run.schema = schema
	for _, spec := range strictDASLCompareSpecs() {
		group, err := strictDASLCompareSetupGroup(ctx, t, root, spec)
		if err != nil {
			return strictDASLCompareReduceError(err)
		}
		run.groups[spec.name] = group
	}
	if t.Feats.HasVersioning {
		run.version = &strictDASLCompareVersion{target: run.groups["versions"].paths["target"], plain: run.groups["versions"].paths["plain"]}
		if err := strictDASLCompareSetupVersion(ctx, t, run); err != nil {
			if strictDASLCompareIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) {
				run.reduce("include-versions setup: %v", err)
			} else {
				return err
			}
		}
	} else {
		run.reduce("versioning is not advertised; include-versions cells reduced")
	}
	baseline, err := strictDASLCompareTakeSnapshot(ctx, t, home, sentinel, run)
	if err != nil {
		return err
	}
	probes, err := strictDASLCompareMandatoryProbes(run)
	if err != nil {
		return err
	}
	optional, err := strictDASLCompareOptionalProbes(run)
	if err != nil {
		return err
	}
	probes = append(probes, optional...)
	probes = append(probes, strictDASLCompareVersionProbes(run)...)
	for index, probe := range probes {
		if err := run.execute(ctx, probe); err != nil {
			t.Errorf("19f.8a %v", err)
			return err
		}
		if index == len(probes)-1 || probes[index+1].group != probe.group {
			if err := strictDASLCompareCheckSnapshot(ctx, t, baseline, home, sentinel, run, probe.group); err != nil {
				t.Errorf("%v", err)
				return err
			}
		}
	}
	if run.full == 0 {
		return harness.NotApplicablef("19f.8a no comparison cell completed; %d reduced", run.reduced)
	}
	t.Notef("19f.8a verified %d comparison/operator cells with %d reduced", run.full, run.reduced)
	return nil
}
