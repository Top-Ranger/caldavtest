package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

func strictDASLCompareOptionalOperand(operator strictDASLOperator, local, literal string) (string, error) {
	if len(operator.operands) != 2 || operator.operands[0] != "operand-property" {
		return "", fmt.Errorf("19f.8a %s opdesc has unsupported operands %v", operator.name.local, operator.operands)
	}
	switch operator.operands[1] {
	case "operand-literal":
		return `<D:literal>` + xmlEsc(literal) + `</D:literal>`, nil
	case "operand-typed-literal":
		return strictDASLCompareTypedOperand(local, "string", literal), nil
	default:
		return "", fmt.Errorf("19f.8a %s opdesc has unsupported operands %v", operator.name.local, operator.operands)
	}
}

func strictDASLComparePatternProbes(runtime *strictDASLCompareRuntime, operator strictDASLOperator, index int) ([]strictDASLCompareProbe, error) {
	for _, pattern := range []string{"alpha%", "a_a", `a\%c`, `a\_c`, `a\\c`, "%"} {
		if _, err := strictDASLCompareWildcard("", pattern); err != nil {
			return nil, err
		}
	}
	var probes []strictDASLCompareProbe
	for _, pattern := range []string{"alpha%", "a_a", `a\%c`, `a\_c`, `a\\c`, "%"} {
		operand, err := strictDASLCompareOptionalOperand(operator, "pattern", pattern)
		if err != nil {
			return nil, err
		}
		want := map[string]bool{}
		for _, fixture := range runtime.spec.fixtures {
			value, ok := strictDASLCompareSimpleText(runtime.values[fixture.name]["pattern"])
			if !ok {
				return nil, fmt.Errorf("19f.8a pattern fixture %s is not simple text", fixture.name)
			}
			matched, err := strictDASLCompareWildcard(value, pattern)
			if err != nil {
				return nil, err
			}
			if matched {
				want[runtime.paths[fixture.name]] = true
			}
		}
		where := `<D:like>` + strictDASLComparePropertyXML("pattern") + operand + `</D:like>`
		probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: fmt.Sprintf("like[%d] %q", index, pattern), root: runtime.root, where: strictDASLCompareFilesWhere(where), want: want})
	}
	return probes, nil
}

func strictDASLCompareLanguage(runtime *strictDASLCompareRuntime, fixture string) (int, string) {
	value := runtime.values[fixture]["label"]
	if value.status != http.StatusOK || value.node == nil {
		return value.status, ""
	}
	return value.status, strictXMLAttr(value.node, strictDASLXMLNamespace, "lang")
}

func strictDASLCompareLanguageDefinedProbes(runtime *strictDASLCompareRuntime, operator strictDASLOperator, index int) ([]strictDASLCompareProbe, error) {
	if len(operator.operands) != 1 || operator.operands[0] != "operand-property" {
		return nil, fmt.Errorf("19f.8a language-defined opdesc has unsupported operands %v", operator.operands)
	}
	defined := map[string]bool{}
	notDefined := map[string]bool{}
	for _, fixture := range runtime.spec.fixtures {
		status, language := strictDASLCompareLanguage(runtime, fixture.name)
		if status != http.StatusOK {
			continue
		}
		if language != "" {
			defined[runtime.paths[fixture.name]] = true
		} else {
			notDefined[runtime.paths[fixture.name]] = true
		}
	}
	where := `<D:language-defined>` + strictDASLComparePropertyXML("label") + `</D:language-defined>`
	return []strictDASLCompareProbe{
		{group: runtime.spec.name, label: fmt.Sprintf("language-defined[%d]", index), root: runtime.root, where: strictDASLCompareFilesWhere(where), want: defined},
		{group: runtime.spec.name, label: fmt.Sprintf("language-not-defined[%d]", index), root: runtime.root, where: strictDASLCompareFilesWhere(`<D:not>` + where + `</D:not>`), want: notDefined},
	}, nil
}

func strictDASLCompareLanguageMatchProbes(runtime *strictDASLCompareRuntime, operator strictDASLOperator, index int) ([]strictDASLCompareProbe, error) {
	var probes []strictDASLCompareProbe
	for _, probe := range []struct {
		literal string
		negate  bool
	}{{"en", false}, {"EN", false}, {"en-US", false}, {"en", true}} {
		operand, err := strictDASLCompareOptionalOperand(operator, "label", probe.literal)
		if err != nil {
			return nil, err
		}
		want := map[string]bool{}
		for _, fixture := range runtime.spec.fixtures {
			status, language := strictDASLCompareLanguage(runtime, fixture.name)
			if status != http.StatusOK {
				continue
			}
			matched := language != "" && strictDASLCompareLanguageMatch(language, probe.literal)
			if probe.negate {
				matched = !matched
			}
			if matched {
				want[runtime.paths[fixture.name]] = true
			}
		}
		where := `<D:language-matches>` + strictDASLComparePropertyXML("label") + operand + `</D:language-matches>`
		if probe.negate {
			where = `<D:not>` + where + `</D:not>`
		}
		probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: fmt.Sprintf("language-matches[%d] %q negate=%v", index, probe.literal, probe.negate), root: runtime.root, where: strictDASLCompareFilesWhere(where), want: want})
	}
	return probes, nil
}

func strictDASLCompareContainsProbes(runtime *strictDASLCompareRuntime, operator strictDASLOperator, index int) ([]strictDASLCompareProbe, error) {
	if !operator.allowPCData || len(operator.operands) != 0 {
		return nil, fmt.Errorf("19f.8a contains opdesc has invalid operands or allow-pcdata")
	}
	var probes []strictDASLCompareProbe
	for _, literal := range []string{"alphaUniqueToken", "common"} {
		want := map[string]bool{}
		for _, fixture := range runtime.spec.fixtures {
			if strings.Contains(fixture.body, literal) {
				want[runtime.paths[fixture.name]] = true
			}
		}
		probes = append(probes, strictDASLCompareProbe{group: runtime.spec.name, label: fmt.Sprintf("contains[%d] %q", index, literal), root: runtime.root, where: strictDASLCompareFilesWhere(`<D:contains>` + xmlEsc(literal) + `</D:contains>`), want: want, contains: true})
	}
	return probes, nil
}

func strictDASLCompareOptionalProbes(run *strictDASLCompareRun) ([]strictDASLCompareProbe, error) {
	var probes []strictDASLCompareProbe
	for index, operator := range run.schema.operators {
		if operator.name.space != davNamespace {
			run.reduce("extension operator %s requires implementation-specific semantics", operator.name.local)
			continue
		}
		var generated []strictDASLCompareProbe
		var err error
		switch operator.name.local {
		case "like":
			generated, err = strictDASLComparePatternProbes(run.groups["patterns"], operator, index)
		case "language-defined":
			generated, err = strictDASLCompareLanguageDefinedProbes(run.groups["languages"], operator, index)
		case "language-matches":
			generated, err = strictDASLCompareLanguageMatchProbes(run.groups["languages"], operator, index)
		case "contains":
			generated, err = strictDASLCompareContainsProbes(run.groups["contents"], operator, index)
		case "is-defined":
			continue
		default:
			run.reduce("operator %s is assigned to a later matrix", operator.name.local)
			continue
		}
		if err != nil {
			return nil, err
		}
		probes = append(probes, generated...)
	}
	return probes, nil
}

func strictDASLCompareReadProperties(ctx context.Context, t *harness.T, path string, locals ...string) (*client.Response, *strictXMLNode, error) {
	props := make([]string, 0, len(locals))
	for _, local := range locals {
		props = append(props, "<D:"+local+"/>")
	}
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, props...), map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, nil, err
	}
	if response.Status != http.StatusMultiStatus {
		return nil, nil, fmt.Errorf("19f.8a PROPFIND %s returned HTTP %d", path, response.Status)
	}
	target, err := strictDASLSingleResponse(t.Client, response, path)
	if err != nil {
		return nil, nil, err
	}
	return response, target, nil
}

func strictDASLCompareValue(target *strictXMLNode, local string) (strictDASLValue, error) {
	return strictDASLResponseValue(target, strictDASLProperty{name: strictPrincipalSearchProperty{space: davNamespace, local: local, prefix: "D"}})
}

func strictDASLCompareHrefs(cl *client.Client, response *client.Response, target *strictXMLNode, local string) ([]string, error) {
	value, err := strictDASLCompareValue(target, local)
	if err != nil {
		return nil, err
	}
	if value.status != http.StatusOK || value.node == nil || strings.TrimSpace(value.node.Text) != "" {
		return nil, fmt.Errorf("19f.8a DAV:%s returned HTTP %d or character data", local, value.status)
	}
	seen := map[string]bool{}
	var result []string
	for _, child := range value.node.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || len(child.Children) != 0 || strings.TrimSpace(child.Text) == "" {
			return nil, fmt.Errorf("19f.8a DAV:%s requires only nonempty href children", local)
		}
		resolved, err := strictDASLResolveHREF(cl, response, strictXMLText(child))
		if err != nil {
			return nil, err
		}
		path := strictDASLPath(resolved)
		if seen[path] {
			return nil, fmt.Errorf("19f.8a DAV:%s contains duplicate href %s", local, path)
		}
		seen[path] = true
		result = append(result, path)
	}
	return result, nil
}

func strictDASLCompareHref(cl *client.Client, response *client.Response, target *strictXMLNode, local string) (string, error) {
	values, err := strictDASLCompareHrefs(cl, response, target, local)
	if err != nil {
		return "", err
	}
	if len(values) != 1 {
		return "", fmt.Errorf("19f.8a DAV:%s contains %d hrefs, want one", local, len(values))
	}
	return values[0], nil
}

func strictDASLCompareVersionPreflight(ctx context.Context, t *harness.T, target string) ([]string, error) {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:options xmlns:D="DAV:"><D:version-history-collection-set/></D:options>`)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", strings.TrimPrefix(target, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	if response.Status >= 400 && response.Status <= 499 {
		return nil, strictDASLCompareSkipf("version preflight returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK {
		return nil, fmt.Errorf("19f.8a version preflight returned HTTP %d", response.Status)
	}
	tokens := davTokens(response.Headers)
	for _, token := range []string{"version-control", "checkout-in-place", "version-history"} {
		if !hasToken(tokens, token) {
			return nil, strictDASLCompareSkipf("version preflight omits DAV:%s", token)
		}
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "options-response" {
		return nil, fmt.Errorf("19f.8a version preflight root is not DAV:options-response")
	}
	sets := strictXMLChildren(root, davNamespace, "version-history-collection-set")
	if len(sets) != 1 {
		return nil, fmt.Errorf("19f.8a version preflight has %d history collection sets", len(sets))
	}
	base := response.URL
	if base == nil {
		base, err = url.Parse(t.Client.Base())
		if err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	var prefixes []string
	for _, child := range sets[0].Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || strings.TrimSpace(child.Text) == "" {
			return nil, fmt.Errorf("19f.8a version preflight has an invalid href")
		}
		resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, strictXMLText(child))
		if err != nil {
			return nil, err
		}
		if !sameOrigin {
			continue
		}
		prefix := strictDASLPath(resolved.EscapedPath())
		if !seen[prefix] {
			seen[prefix] = true
			prefixes = append(prefixes, prefix)
		}
	}
	if len(prefixes) == 0 {
		return nil, strictDASLCompareSkipf("version preflight advertised no same-origin history collection")
	}
	return prefixes, nil
}

func strictDASLCompareVersionMethod(ctx context.Context, t *harness.T, method, path string, body []byte, allowed ...int) (*client.Response, error) {
	headers := map[string]string{}
	if body != nil {
		headers["Content-Type"] = "text/plain; charset=utf-8"
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, strings.TrimPrefix(path, "/"), body, headers)
	if err != nil {
		return nil, err
	}
	if response.Status >= 400 && response.Status <= 499 {
		return nil, strictDASLCompareSkipf("%s %s returned HTTP %d", method, path, response.Status)
	}
	for _, status := range allowed {
		if response.Status == status {
			return response, nil
		}
	}
	return nil, fmt.Errorf("19f.8a %s %s returned HTTP %d", method, path, response.Status)
}

func strictDASLCompareSetupVersion(ctx context.Context, t *harness.T, run *strictDASLCompareRun) error {
	version := run.version
	prefixes, err := strictDASLCompareVersionPreflight(ctx, t, version.target)
	if err != nil {
		return err
	}
	if _, err := strictDASLCompareVersionMethod(ctx, t, "VERSION-CONTROL", version.target, nil, http.StatusOK, http.StatusCreated); err != nil {
		return err
	}
	response, target, err := strictDASLCompareReadProperties(ctx, t, version.target, "checked-in", "checked-out", "version-history")
	if err != nil {
		return err
	}
	version.old, err = strictDASLCompareHref(t.Client, response, target, "checked-in")
	if err != nil {
		return err
	}
	version.history, err = strictDASLCompareHref(t.Client, response, target, "version-history")
	if err != nil {
		return err
	}
	checkedOut, err := strictDASLCompareValue(target, "checked-out")
	if err != nil || checkedOut.status >= 200 && checkedOut.status <= 299 {
		return fmt.Errorf("19f.8a initial target has a checked-out value")
	}
	if version.old == version.target || version.old == version.history || version.history == version.target || !strictVersionLifecyclePrefixMatch(version.history, prefixes) {
		return strictDASLCompareSkipf("initial version or history URL is outside the preflighted collections")
	}
	if _, err := strictDASLCompareVersionMethod(ctx, t, "CHECKOUT", version.target, nil, http.StatusOK, http.StatusNoContent); err != nil {
		return err
	}
	if _, err := strictDASLCompareVersionMethod(ctx, t, "PUT", version.target, []byte("v2"), http.StatusOK, http.StatusCreated, http.StatusNoContent); err != nil {
		return err
	}
	checkin, err := strictDASLCompareVersionMethod(ctx, t, "CHECKIN", version.target, nil, http.StatusOK, http.StatusCreated)
	if err != nil {
		return err
	}
	location := strings.TrimSpace(checkin.Headers.Get("Location"))
	parsed, err := url.Parse(location)
	if err != nil || location == "" || !parsed.IsAbs() || parsed.Host == "" {
		return fmt.Errorf("19f.8a CHECKIN returned invalid Location %q", location)
	}
	version.new, err = strictDASLResolveHREF(t.Client, checkin, location)
	if err != nil {
		return err
	}
	version.new = strictDASLPath(version.new)
	if version.new == version.old || version.new == version.target || version.new == version.history {
		return fmt.Errorf("19f.8a CHECKIN reused lifecycle URL %s", version.new)
	}
	response, target, err = strictDASLCompareReadProperties(ctx, t, version.target, "checked-in")
	if err != nil {
		return err
	}
	checkedIn, err := strictDASLCompareHref(t.Client, response, target, "checked-in")
	if err != nil {
		return err
	}
	if checkedIn != version.new {
		return fmt.Errorf("19f.8a checked-in = %s, want %s", checkedIn, version.new)
	}
	response, history, err := strictDASLCompareReadProperties(ctx, t, version.history, "version-set", "root-version")
	if err != nil {
		return err
	}
	versions, err := strictDASLCompareHrefs(t.Client, response, history, "version-set")
	if err != nil {
		return err
	}
	if len(versions) != 2 || !strictHrefSetEqual(versions, []string{version.old, version.new}) {
		return fmt.Errorf("19f.8a version-set = %v, want %v", versions, []string{version.old, version.new})
	}
	root, err := strictDASLCompareHref(t.Client, response, history, "root-version")
	if err != nil {
		return err
	}
	if root != version.old {
		return fmt.Errorf("19f.8a root-version = %s, want %s", root, version.old)
	}
	return nil
}

func strictDASLCompareVersionProbes(run *strictDASLCompareRun) []strictDASLCompareProbe {
	version := run.version
	if version == nil || version.history == "" || version.old == "" || version.new == "" {
		return nil
	}
	root := run.groups["versions"].root
	controlWant := strictDASLCompareSet(run.groups["versions"], "target", "plain")
	includeWant := strictDASLCompareSet(run.groups["versions"], "target", "plain")
	includeWant[version.old] = true
	includeWant[version.new] = true
	return []strictDASLCompareProbe{
		{group: "versions", label: "versions control", root: root, where: strictDASLCompareFilesWhere(""), want: controlWant},
		{group: "versions", label: "versions include-versions", root: root, where: strictDASLCompareFilesWhere(""), want: includeWant, optional: true, includeVersions: true},
	}
}
