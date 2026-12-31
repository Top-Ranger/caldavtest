package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictDASLCompareCaseID = "19f.8a-dasl-basicsearch-comparison-matrix"
const strictDASLCompareNamespace = "urn:caldavtest:dasl-compare"

type strictDASLCompareTruth int8

const (
	strictDASLCompareUnknown strictDASLCompareTruth = -1
	strictDASLCompareFalse   strictDASLCompareTruth = 0
	strictDASLCompareTrue    strictDASLCompareTruth = 1
)

type strictDASLCompareFixture struct {
	name       string
	body       string
	properties map[string]string
}

type strictDASLCompareGroup struct {
	name       string
	properties []string
	fixtures   []strictDASLCompareFixture
}

type strictDASLCompareRuntime struct {
	spec   strictDASLCompareGroup
	root   string
	paths  map[string]string
	values map[string]map[string]strictDASLValue
}

type strictDASLCompareProbe struct {
	group           string
	label           string
	root            string
	where           string
	orderby         string
	want            map[string]bool
	order           []string
	optional        bool
	contains        bool
	includeVersions bool
}

type strictDASLCompareVersion struct {
	target  string
	plain   string
	history string
	old     string
	new     string
}

type strictDASLCompareSnapshot struct {
	members map[string][]string
	bodies  map[string]string
}

type strictDASLCompareRun struct {
	t       *harness.T
	schema  strictDASLSchema
	groups  map[string]*strictDASLCompareRuntime
	version *strictDASLCompareVersion
	full    int
	reduced int
}

type strictDASLCompareResult struct {
	order        []string
	responses    map[string]*strictXMLNode
	truncated    bool
	scoreMissing int
}

type strictDASLCompareSkipError struct {
	reason string
}

func (err *strictDASLCompareSkipError) Error() string {
	return err.reason
}

func strictDASLCompareSkipf(format string, args ...any) error {
	return &strictDASLCompareSkipError{reason: fmt.Sprintf(format, args...)}
}

func strictDASLCompareIsSkip(err error) bool {
	var target *strictDASLCompareSkipError
	return errors.As(err, &target)
}

func strictDASLCompareNot(value strictDASLCompareTruth) strictDASLCompareTruth {
	switch value {
	case strictDASLCompareTrue:
		return strictDASLCompareFalse
	case strictDASLCompareFalse:
		return strictDASLCompareTrue
	default:
		return strictDASLCompareUnknown
	}
}

func strictDASLCompareAnd(left, right strictDASLCompareTruth) strictDASLCompareTruth {
	if left == strictDASLCompareFalse || right == strictDASLCompareFalse {
		return strictDASLCompareFalse
	}
	if left == strictDASLCompareUnknown || right == strictDASLCompareUnknown {
		return strictDASLCompareUnknown
	}
	return strictDASLCompareTrue
}

func strictDASLCompareOr(left, right strictDASLCompareTruth) strictDASLCompareTruth {
	if left == strictDASLCompareTrue || right == strictDASLCompareTrue {
		return strictDASLCompareTrue
	}
	if left == strictDASLCompareUnknown || right == strictDASLCompareUnknown {
		return strictDASLCompareUnknown
	}
	return strictDASLCompareFalse
}

func strictDASLCompareWildcard(value, pattern string) (bool, error) {
	type token struct {
		kind  byte
		value rune
	}
	var tokens []token
	runes := []rune(pattern)
	for index := 0; index < len(runes); index++ {
		switch runes[index] {
		case '%':
			tokens = append(tokens, token{kind: '%'})
		case '_':
			tokens = append(tokens, token{kind: '_'})
		case '\\':
			index++
			if index == len(runes) || runes[index] != '%' && runes[index] != '_' && runes[index] != '\\' {
				return false, fmt.Errorf("invalid like escape sequence")
			}
			tokens = append(tokens, token{kind: 'l', value: runes[index]})
		default:
			tokens = append(tokens, token{kind: 'l', value: runes[index]})
		}
	}
	valueRunes := []rune(value)
	previous := make([]bool, len(valueRunes)+1)
	previous[0] = true
	for _, currentToken := range tokens {
		current := make([]bool, len(valueRunes)+1)
		if currentToken.kind == '%' {
			current[0] = previous[0]
			for index := 1; index <= len(valueRunes); index++ {
				current[index] = previous[index] || current[index-1]
			}
		} else {
			for index := 1; index <= len(valueRunes); index++ {
				current[index] = previous[index-1] && (currentToken.kind == '_' || currentToken.value == valueRunes[index-1])
			}
		}
		previous = current
	}
	return previous[len(valueRunes)], nil
}

func strictDASLCompareLanguageMatch(language, literal string) bool {
	language = strings.ToLower(strings.TrimSpace(language))
	literal = strings.ToLower(strings.TrimSpace(literal))
	return language != "" && literal != "" && (language == literal || strings.HasPrefix(language, literal+"-"))
}

func strictDASLCompareProperty(local string) strictDASLProperty {
	return strictDASLProperty{name: strictPrincipalSearchProperty{space: strictDASLCompareNamespace, local: local, prefix: "X"}}
}

func strictDASLComparePropertyXML(local string) string {
	return `<D:prop><X:` + local + ` xmlns:X="` + strictDASLCompareNamespace + `"/></D:prop>`
}

func strictDASLCompareFilesWhere(inner string) string {
	if inner == "" {
		return `<D:not><D:is-collection/></D:not>`
	}
	return `<D:and><D:not><D:is-collection/></D:not>` + inner + `</D:and>`
}

func strictDASLCompareBody(probe strictDASLCompareProbe) []byte {
	include := ""
	if probe.includeVersions {
		include = "<D:include-versions/>"
	}
	order := ""
	if probe.orderby != "" {
		order = "<D:orderby>" + probe.orderby + "</D:orderby>"
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:searchrequest xmlns:D="DAV:"><D:basicsearch><D:select><D:prop><D:resourcetype/></D:prop></D:select><D:from><D:scope><D:href>` + xmlEsc(strictDASLPath(probe.root)) + `</D:href><D:depth>1</D:depth>` + include + `</D:scope></D:from><D:where>` + probe.where + `</D:where>` + order + `</D:basicsearch></D:searchrequest>`)
}

func strictDASLCompareParseResponse(cl *client.Client, response *client.Response, probe strictDASLCompareProbe) (strictDASLCompareResult, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictDASLCompareResult{}, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return strictDASLCompareResult{}, fmt.Errorf("SEARCH response root is not DAV:multistatus")
	}
	result := strictDASLCompareResult{responses: map[string]*strictXMLNode{}}
	property := strictDASLProperty{name: strictPrincipalSearchProperty{space: davNamespace, local: "resourcetype", prefix: "D"}}
	for _, target := range strictXMLChildren(root, davNamespace, "response") {
		hrefs := strictXMLChildren(target, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return strictDASLCompareResult{}, fmt.Errorf("SEARCH response requires one nonempty href")
		}
		resolved, err := strictDASLResolveHREF(cl, response, strictXMLText(hrefs[0]))
		if err != nil {
			return strictDASLCompareResult{}, err
		}
		href := strictDASLPath(resolved)
		if result.responses[href] != nil {
			return strictDASLCompareResult{}, fmt.Errorf("SEARCH returned duplicate href %s", href)
		}
		statusNode := strictXMLFirst(target, davNamespace, "status")
		if statusNode != nil {
			code, err := dav.StatusCode(strictXMLText(statusNode))
			if err != nil {
				return strictDASLCompareResult{}, err
			}
			if href == strictDASLPath(probe.root) && code == http.StatusInsufficientStorage {
				result.truncated = true
				result.responses[href] = target
				continue
			}
			return strictDASLCompareResult{}, fmt.Errorf("SEARCH response %s has unexpected response-level status %q", href, strictXMLText(statusNode))
		}
		value, err := strictDASLResponseValue(target, property)
		if err != nil {
			return strictDASLCompareResult{}, fmt.Errorf("SEARCH response %s: %w", href, err)
		}
		if value.status != http.StatusOK || value.node == nil || strictXMLFirst(value.node, davNamespace, "collection") != nil {
			return strictDASLCompareResult{}, fmt.Errorf("SEARCH response %s returned HTTP %d or a collection resourcetype", href, value.status)
		}
		scores := strictXMLChildren(target, davNamespace, "score")
		if len(scores) > 1 {
			return strictDASLCompareResult{}, fmt.Errorf("SEARCH response %s contains %d scores", href, len(scores))
		}
		if len(scores) == 1 {
			score, err := strconv.Atoi(strictXMLText(scores[0]))
			if err != nil || score < 0 || score > 10000 {
				return strictDASLCompareResult{}, fmt.Errorf("SEARCH response %s has invalid score %q", href, strictXMLText(scores[0]))
			}
		} else if probe.contains {
			result.scoreMissing++
		}
		result.order = append(result.order, href)
		result.responses[href] = target
	}
	return result, nil
}

func strictDASLCompareSearch(ctx context.Context, t *harness.T, probe strictDASLCompareProbe) (strictDASLCompareResult, int, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "SEARCH", probe.root, strictDASLCompareBody(probe), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictDASLCompareResult{}, 0, err
	}
	if response.Status != http.StatusMultiStatus {
		return strictDASLCompareResult{}, response.Status, nil
	}
	result, err := strictDASLCompareParseResponse(t.Client, response, probe)
	return result, response.Status, err
}

func (run *strictDASLCompareRun) reduce(format string, args ...any) {
	run.reduced++
	run.t.Notef("19f.8a reduced: "+format, args...)
}

func (run *strictDASLCompareRun) execute(ctx context.Context, probe strictDASLCompareProbe) error {
	result, status, err := strictDASLCompareSearch(ctx, run.t, probe)
	if err == nil && status != http.StatusMultiStatus {
		if probe.optional && status >= 400 && status <= 499 {
			run.reduce("%s returned HTTP %d; optional feature coverage reduced", probe.label, status)
			return nil
		}
		err = fmt.Errorf("SEARCH returned HTTP %d", status)
	}
	if errors.Is(err, fixtures.ErrUnsupported) {
		run.reduce("%s: %v", probe.label, err)
		return nil
	}
	if err != nil {
		return fmt.Errorf("%s: %w", probe.label, err)
	}
	if result.truncated {
		run.reduce("%s encountered truncation assigned to 19f.8", probe.label)
		return nil
	}
	if err := strictDASLRequireSet(strictDASLResult{order: result.order, responses: result.responses}, probe.want); err != nil {
		return fmt.Errorf("%s: %w", probe.label, err)
	}
	if probe.order != nil && !equalStringSlices(result.order, probe.order) {
		return fmt.Errorf("%s: result order = %v, want %v", probe.label, result.order, probe.order)
	}
	if probe.contains && result.scoreMissing != 0 {
		run.t.Notef("SHOULD: 19f.8a %s omitted DAV:score on %d responses", probe.label, result.scoreMissing)
	}
	run.full++
	return nil
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func strictDASLCompareAnyOther(schema strictDASLSchema, capability string) bool {
	for _, property := range schema.properties {
		if !property.anyOther {
			continue
		}
		switch capability {
		case "searchable":
			if property.searchable {
				return true
			}
		case "sortable":
			if property.sortable {
				return true
			}
		}
	}
	return false
}

func strictDASLCompareReduceError(err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) || strictDASLCompareIsSkip(err) {
		return harness.NotApplicablef("19f.8a %v", err)
	}
	return err
}

func strictDASLCompareTakeSnapshot(ctx context.Context, t *harness.T, home, sentinel string, run *strictDASLCompareRun) (strictDASLCompareSnapshot, error) {
	snapshot := strictDASLCompareSnapshot{members: map[string][]string{}, bodies: map[string]string{}}
	collections := []string{home}
	paths := []string{sentinel}
	for _, group := range run.groups {
		collections = append(collections, group.root)
		for _, path := range group.paths {
			paths = append(paths, path)
		}
	}
	if run.version != nil {
		if run.version.history != "" {
			collections = append(collections, run.version.history)
		}
		for _, path := range []string{run.version.old, run.version.new} {
			if path != "" {
				paths = append(paths, path)
			}
		}
	}
	for _, collection := range collections {
		members := strictLiveMembers(ctx, t, collection, "19f.8a state snapshot")
		if members == nil {
			return strictDASLCompareSnapshot{}, fmt.Errorf("19f.8a state snapshot PROPFIND %s failed", collection)
		}
		snapshot.members[strictDASLPath(collection)] = members
	}
	for _, path := range paths {
		response, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return strictDASLCompareSnapshot{}, err
		}
		if response.Status != http.StatusOK {
			return strictDASLCompareSnapshot{}, fmt.Errorf("19f.8a state snapshot GET %s returned HTTP %d", path, response.Status)
		}
		snapshot.bodies[strictDASLPath(path)] = string(response.Body)
	}
	return snapshot, nil
}

func strictDASLCompareCheckSnapshot(ctx context.Context, t *harness.T, baseline strictDASLCompareSnapshot, home, sentinel string, run *strictDASLCompareRun, label string) error {
	actual, err := strictDASLCompareTakeSnapshot(ctx, t, home, sentinel, run)
	if err != nil {
		return err
	}
	if !equalCompareSnapshots(baseline, actual) {
		return fmt.Errorf("19f.8a %s changed protected membership or content", label)
	}
	return nil
}

func equalCompareSnapshots(left, right strictDASLCompareSnapshot) bool {
	if len(left.members) != len(right.members) || len(left.bodies) != len(right.bodies) {
		return false
	}
	for path, members := range left.members {
		if !strictHrefSetEqual(members, right.members[path]) {
			return false
		}
	}
	for path, body := range left.bodies {
		if right.bodies[path] != body {
			return false
		}
	}
	return true
}

func strictDASLCompareCleanupVersion(ctx context.Context, t *harness.T, version *strictDASLCompareVersion) error {
	if version == nil || version.history == "" {
		return nil
	}
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodDelete, Path: version.history, NoRedirect: true})
	if err != nil {
		return err
	}
	if response.Status < 200 || response.Status >= 300 && response.Status != http.StatusNotFound {
		return fmt.Errorf("19f.8a history DELETE %s returned HTTP %d", version.history, response.Status)
	}
	for _, path := range []string{version.old, version.new} {
		if path == "" {
			continue
		}
		response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
		if err != nil {
			return err
		}
		if response.Status != http.StatusNotFound {
			return fmt.Errorf("19f.8a deleted version GET %s returned HTTP %d", path, response.Status)
		}
	}
	return nil
}

func registerStrictDASLCompare(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-dasl",
		Cases: []harness.Case{{
			ID: strictDASLCompareCaseID, Group: "strict-dasl", Kind: harness.Positive,
			Requires: []string{"DAV:basicsearch"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasDASL },
			SkipDetail: "DAV:basicsearch is not advertised",
			Run:        strictDASLCompareRunCase,
		}},
	})
}
