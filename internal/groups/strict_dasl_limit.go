package groups

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictDASLLimitCaseID = "19f.8-dasl-ordered-result-truncation"

type strictDASLLimitFixture struct {
	path  string
	body  string
	value string
}

type strictDASLLimitProbe struct {
	label       string
	requestPath string
	scopeHref   string
	direction   string
	limit       int
}

type strictDASLLimitResult struct {
	order         []string
	responseCount int
	truncated     bool
}

type strictDASLLimitAssessment struct {
	complete   bool
	partial    bool
	meaningful bool
	highest    bool
	overLimit  bool
	members    int
}

type strictDASLLimitSnapshot struct {
	members []string
	bodies  map[string]string
}

type strictDASLLimitRun struct {
	t          *harness.T
	completed  int
	meaningful int
	complete   int
	partial    int
	reduced    int
}

func strictDASLLimitProperty() strictDASLProperty {
	return strictDASLProperty{name: strictPrincipalSearchProperty{space: davNamespace, local: "getcontentlength", prefix: "D"}}
}

func strictDASLLimitNewProbe(requestPath, direction string, limit int) strictDASLLimitProbe {
	label := direction + " nresults=" + strconv.Itoa(limit)
	if limit == 0 {
		label = direction + " unlimited control"
	}
	return strictDASLLimitProbe{
		label: label, requestPath: requestPath, scopeHref: strictDASLPath(requestPath),
		direction: direction, limit: limit,
	}
}

func strictDASLLimitBody(probe strictDASLLimitProbe) []byte {
	direction := ""
	switch probe.direction {
	case "ascending":
		direction = "<D:ascending/>"
	case "descending":
		direction = "<D:descending/>"
	}
	limit := ""
	if probe.limit > 0 {
		limit = "<D:limit><D:nresults>" + strconv.Itoa(probe.limit) + "</D:nresults></D:limit>"
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:searchrequest xmlns:D="DAV:"><D:basicsearch><D:select><D:prop><D:getcontentlength/></D:prop></D:select><D:from><D:scope><D:href>` + xmlEsc(probe.scopeHref) + `</D:href><D:depth>1</D:depth></D:scope></D:from><D:where><D:not><D:is-collection/></D:not></D:where><D:orderby><D:order><D:prop><D:getcontentlength/></D:prop>` + direction + `</D:order></D:orderby>` + limit + `</D:basicsearch></D:searchrequest>`)
}

func strictDASLLimitNumeric(value string) (*big.Int, error) {
	text := strings.TrimSpace(value)
	if text == "" {
		return nil, fmt.Errorf("empty getcontentlength")
	}
	number, ok := new(big.Int).SetString(text, 10)
	if !ok || number.Sign() < 0 {
		return nil, fmt.Errorf("invalid unsigned getcontentlength %q", value)
	}
	return number, nil
}

func strictDASLLimitExpected(fixturesOut []strictDASLLimitFixture, direction string) ([]string, error) {
	if len(fixturesOut) == 0 {
		return nil, fmt.Errorf("ordered fixture set is empty")
	}
	values := map[string]*big.Int{}
	for _, fixture := range fixturesOut {
		path := strictDASLPath(fixture.path)
		value, err := strictDASLLimitNumeric(fixture.value)
		if err != nil {
			return nil, fmt.Errorf("fixture %s: %w", path, err)
		}
		for otherPath, other := range values {
			if value.Cmp(other) == 0 {
				return nil, fmt.Errorf("fixtures %s and %s have ambiguous equal ordering values", path, otherPath)
			}
		}
		values[path] = value
	}
	order := make([]string, 0, len(values))
	for path := range values {
		order = append(order, path)
	}
	sort.Slice(order, func(i, j int) bool {
		comparison := values[order[i]].Cmp(values[order[j]])
		if direction == "descending" {
			return comparison > 0
		}
		return comparison < 0
	})
	return order, nil
}

func strictDASLLimitReadBaseline(ctx context.Context, t *harness.T, fixturesOut []strictDASLLimitFixture) ([]strictDASLLimitFixture, error) {
	property := strictDASLLimitProperty()
	result := make([]strictDASLLimitFixture, 0, len(fixturesOut))
	for _, fixture := range fixturesOut {
		response, err := t.Fixtures.Request(ctx, "PROPFIND", fixture.path, dav.PropfindBody(false, "<D:getcontentlength/>"), map[string]string{"Depth": "0"})
		if err != nil {
			return nil, err
		}
		if response.Status != http.StatusMultiStatus {
			return nil, fmt.Errorf("19f.8 baseline PROPFIND %s returned HTTP %d", fixture.path, response.Status)
		}
		target, err := strictDASLSingleResponse(t.Client, response, fixture.path)
		if err != nil {
			return nil, err
		}
		value, err := strictDASLResponseValue(target, property)
		if err != nil {
			return nil, fmt.Errorf("19f.8 baseline %s: %w", fixture.path, err)
		}
		if value.status != http.StatusOK || value.node == nil || len(value.node.Children) != 0 {
			return nil, fmt.Errorf("19f.8 baseline %s getcontentlength returned HTTP %d or structured content", fixture.path, value.status)
		}
		number, err := strictDASLLimitNumeric(strictXMLText(value.node))
		if err != nil {
			return nil, fmt.Errorf("19f.8 baseline %s: %w", fixture.path, err)
		}
		if number.Cmp(new(big.Int).SetInt64(int64(len(fixture.body)))) != 0 {
			return nil, fmt.Errorf("19f.8 baseline %s getcontentlength %s does not match its %d-byte body", fixture.path, number, len(fixture.body))
		}
		fixture.path = strictDASLPath(fixture.path)
		fixture.value = strictXMLText(value.node)
		result = append(result, fixture)
	}
	return result, nil
}

func strictDASLLimitBaselines(fixturesOut []strictDASLLimitFixture) map[string]string {
	result := map[string]string{}
	for _, fixture := range fixturesOut {
		result[strictDASLPath(fixture.path)] = fixture.value
	}
	return result
}

func strictDASLLimitParseResponse(cl *client.Client, response *client.Response, probe strictDASLLimitProbe, baselines map[string]string) (strictDASLLimitResult, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictDASLLimitResult{}, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return strictDASLLimitResult{}, fmt.Errorf("SEARCH response root is not DAV:multistatus")
	}
	result := strictDASLLimitResult{}
	seen := map[string]bool{}
	property := strictDASLLimitProperty()
	for _, target := range strictXMLChildren(root, davNamespace, "response") {
		result.responseCount++
		hrefs := strictXMLChildren(target, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH response requires one nonempty href")
		}
		resolved, err := strictDASLResolveHREF(cl, response, strictXMLText(hrefs[0]))
		if err != nil {
			return strictDASLLimitResult{}, err
		}
		href := strictDASLPath(resolved)
		if seen[href] {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH returned duplicate href %s", href)
		}
		seen[href] = true
		statusNode := strictXMLFirst(target, davNamespace, "status")
		if href == strictDASLPath(probe.requestPath) {
			if statusNode == nil {
				return strictDASLLimitResult{}, fmt.Errorf("SEARCH arbiter response omitted its 507 status")
			}
			code, err := dav.StatusCode(strictXMLText(statusNode))
			if err != nil {
				return strictDASLLimitResult{}, err
			}
			if code != http.StatusInsufficientStorage {
				return strictDASLLimitResult{}, fmt.Errorf("SEARCH arbiter response has HTTP %d instead of 507", code)
			}
			result.truncated = true
			continue
		}
		if statusNode != nil {
			code, err := dav.StatusCode(strictXMLText(statusNode))
			if err != nil {
				return strictDASLLimitResult{}, err
			}
			if code == http.StatusInsufficientStorage {
				return strictDASLLimitResult{}, fmt.Errorf("SEARCH truncation 507 is on non-arbiter href %s", href)
			}
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH member %s has response-level status %q instead of propstat", href, strictXMLText(statusNode))
		}
		baseline, ok := baselines[href]
		if !ok {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH returned non-matching or out-of-scope href %s", href)
		}
		if len(strictXMLChildren(target, davNamespace, "propstat")) == 0 {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH response %s omitted DAV:propstat", href)
		}
		value, err := strictDASLResponseValue(target, property)
		if err != nil {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH response %s: %w", href, err)
		}
		if value.status != http.StatusOK || value.node == nil || len(value.node.Children) != 0 {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH response %s getcontentlength returned HTTP %d or structured content", href, value.status)
		}
		actual, err := strictDASLLimitNumeric(strictXMLText(value.node))
		if err != nil {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH response %s: %w", href, err)
		}
		expected, err := strictDASLLimitNumeric(baseline)
		if err != nil {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH response %s baseline: %w", href, err)
		}
		if actual.Cmp(expected) != 0 {
			return strictDASLLimitResult{}, fmt.Errorf("SEARCH response %s getcontentlength %s differs from baseline %s", href, actual, expected)
		}
		result.order = append(result.order, href)
	}
	return result, nil
}

func strictDASLLimitSearch(ctx context.Context, t *harness.T, probe strictDASLLimitProbe, baselines map[string]string) (strictDASLLimitResult, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "SEARCH", probe.requestPath, strictDASLLimitBody(probe), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictDASLLimitResult{}, err
	}
	if response.Status != http.StatusMultiStatus {
		return strictDASLLimitResult{}, fmt.Errorf("SEARCH returned HTTP %d", response.Status)
	}
	return strictDASLLimitParseResponse(t.Client, response, probe, baselines)
}

func strictDASLLimitAssess(probe strictDASLLimitProbe, result strictDASLLimitResult, expected []string) (strictDASLLimitAssessment, error) {
	assessment := strictDASLLimitAssessment{members: len(result.order), overLimit: probe.limit > 0 && result.responseCount > probe.limit}
	if len(expected) == 0 {
		return assessment, fmt.Errorf("ordered fixture set is empty")
	}
	expectedSet := map[string]bool{}
	for _, path := range expected {
		expectedSet[path] = true
	}
	seen := map[string]bool{}
	for _, path := range result.order {
		if !expectedSet[path] {
			return assessment, fmt.Errorf("SEARCH returned unexpected href %s", path)
		}
		if seen[path] {
			return assessment, fmt.Errorf("SEARCH returned duplicate href %s", path)
		}
		seen[path] = true
	}
	assessment.complete = len(result.order) == len(expected)
	if probe.limit == 0 && (!assessment.complete || result.truncated) {
		return assessment, fmt.Errorf("valid control returned %d member responses with truncation %v, want the complete untruncated set", len(result.order), result.truncated)
	}
	if assessment.complete {
		if result.truncated {
			return assessment, fmt.Errorf("complete result set was marked truncated with search-arbiter 507")
		}
		if !slices.Equal(result.order, expected) {
			return assessment, fmt.Errorf("complete results are not in requested order: got %v, want %v", result.order, expected)
		}
		assessment.meaningful = true
		return assessment, nil
	}
	assessment.partial = true
	if !result.truncated {
		return assessment, fmt.Errorf("partial result set with %d of %d members omitted search-arbiter 507", len(result.order), len(expected))
	}
	position := 0
	for _, path := range result.order {
		for position < len(expected) && expected[position] != path {
			position++
		}
		if position == len(expected) {
			return assessment, fmt.Errorf("partial results are not an ordered subsequence: got %v, directed order %v", result.order, expected)
		}
		position++
	}
	assessment.highest = slices.Equal(result.order, expected[:len(result.order)])
	assessment.meaningful = len(result.order) > 0
	return assessment, nil
}

func (run *strictDASLLimitRun) reduce(format string, args ...any) {
	run.reduced++
	run.t.Notef("19f.8 reduced: "+format, args...)
}

func (run *strictDASLLimitRun) record(probe strictDASLLimitProbe, result strictDASLLimitResult, assessment strictDASLLimitAssessment, expected []string) {
	run.completed++
	if assessment.meaningful {
		run.meaningful++
	}
	if assessment.complete {
		run.complete++
	}
	if assessment.partial {
		run.partial++
	}
	if assessment.overLimit {
		run.t.Notef("19f.8 %s returned %d DAV:response elements with nresults=%d; the server MAY disregard the requested maximum", probe.label, result.responseCount, probe.limit)
	}
	if assessment.partial && assessment.members == 0 {
		run.t.Notef("SHOULD: 19f.8 %s truncation omitted partial results", probe.label)
	}
	if assessment.partial && assessment.members > 0 && !assessment.highest {
		run.t.Notef("SHOULD: 19f.8 %s returned ordered but non-highest members %v; highest prefix is %v", probe.label, result.order, expected[:assessment.members])
	}
}

func strictDASLLimitReduceError(err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return harness.NotApplicablef("19f.8 %v", err)
	}
	return err
}

func strictDASLLimitTakeSnapshot(ctx context.Context, t *harness.T, home string, paths []string) (strictDASLLimitSnapshot, error) {
	members := strictLiveMembers(ctx, t, home, "19f.8 state snapshot")
	if members == nil {
		return strictDASLLimitSnapshot{}, fmt.Errorf("19f.8 state snapshot PROPFIND %s failed", home)
	}
	snapshot := strictDASLLimitSnapshot{members: members, bodies: map[string]string{}}
	for _, path := range paths {
		response, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return strictDASLLimitSnapshot{}, err
		}
		if response.Status != http.StatusOK {
			return strictDASLLimitSnapshot{}, fmt.Errorf("19f.8 state snapshot GET %s returned HTTP %d", path, response.Status)
		}
		snapshot.bodies[strictDASLPath(path)] = string(response.Body)
	}
	return snapshot, nil
}

func strictDASLLimitCheckState(ctx context.Context, t *harness.T, baseline strictDASLLimitSnapshot, home string, paths []string, label string) error {
	actual, err := strictDASLLimitTakeSnapshot(ctx, t, home, paths)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, baseline) {
		return fmt.Errorf("19f.8 %s changed protected membership or content: before %+v after %+v", label, baseline, actual)
	}
	return nil
}

func strictDASLLimitRunCase(ctx context.Context, t *harness.T) (runErr error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	original := strictLiveMembers(ctx, t, home, "19f.8 original home")
	if original == nil {
		return fmt.Errorf("19f.8 original home is unavailable")
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	sentinel := t.Fixtures.HomePath(home, "strict-dasl-limit-sentinel.txt")
	sentinelBody := "strict-dasl-limit-sentinel"
	sentinelCreated := false
	defer func() {
		if sentinelCreated {
			response, err := t.Fixtures.GET(cleanupCtx, sentinel)
			if err != nil {
				t.Errorf("19f.8 sentinel GET: %v", err)
			} else if response.Status != http.StatusOK || string(response.Body) != sentinelBody {
				t.Errorf("19f.8 unrelated sentinel changed: HTTP %d body %q", response.Status, response.Body)
			}
		}
		if errs := t.Fixtures.Cleanup(cleanupCtx); len(errs) != 0 && runErr == nil {
			runErr = fmt.Errorf("19f.8 explicit cleanup: %v", errs)
		}
		if members := strictLiveMembers(cleanupCtx, t, home, "19f.8 restored home"); !strictHrefSetEqual(members, original) {
			t.Errorf("19f.8 restored home members = %v, want original %v", members, original)
		}
	}()
	if err := putText(ctx, t, sentinel, sentinelBody); err != nil {
		return err
	}
	sentinelCreated = true
	root := mkDavCol(ctx, t, "strict-dasl-limit")
	fixturesOut := []strictDASLLimitFixture{
		{path: root + "/a.txt", body: "x"},
		{path: root + "/b.txt", body: "yy"},
		{path: root + "/c.txt", body: "zzz"},
		{path: root + "/d.txt", body: "wwww"},
	}
	protected := []string{sentinel}
	for _, fixture := range fixturesOut {
		if err := putText(ctx, t, fixture.path, fixture.body); err != nil {
			return err
		}
		response, err := t.Fixtures.GET(ctx, fixture.path)
		if err != nil {
			return err
		}
		if response.Status != http.StatusOK || string(response.Body) != fixture.body {
			return fmt.Errorf("19f.8 fixture GET %s returned HTTP %d with changed content", fixture.path, response.Status)
		}
		protected = append(protected, fixture.path)
	}
	expectedMembers := append(append([]string(nil), original...), strictDASLPath(sentinel), strictDASLPath(root))
	if members := strictLiveMembers(ctx, t, home, "19f.8 generated home"); !strictHrefSetEqual(members, expectedMembers) {
		t.Errorf("19f.8 generated home members = %v, want %v", members, expectedMembers)
		return fmt.Errorf("19f.8 generated home membership differs")
	}
	baselineFixtures, err := strictDASLLimitReadBaseline(ctx, t, fixturesOut)
	if err != nil {
		return strictDASLLimitReduceError(err)
	}
	baselines := strictDASLLimitBaselines(baselineFixtures)
	expected := map[string][]string{}
	for _, direction := range []string{"ascending", "descending", ""} {
		order, err := strictDASLLimitExpected(baselineFixtures, direction)
		if err != nil {
			return fmt.Errorf("19f.8 %s fixture ordering: %w", direction, err)
		}
		expected[direction] = order
	}
	baselineState, err := strictDASLLimitTakeSnapshot(ctx, t, home, protected)
	if err != nil {
		return err
	}
	if baselineState.bodies[strictDASLPath(sentinel)] != sentinelBody {
		return fmt.Errorf("19f.8 unrelated sentinel baseline changed")
	}
	run := &strictDASLLimitRun{t: t}
	for _, direction := range []string{"ascending", "descending"} {
		control := strictDASLLimitNewProbe(root, direction, 0)
		result, searchErr := strictDASLLimitSearch(ctx, t, control, baselines)
		stateErr := strictDASLLimitCheckState(ctx, t, baselineState, home, protected, control.label)
		if stateErr != nil {
			t.Errorf("%v", stateErr)
			return stateErr
		}
		if errors.Is(searchErr, fixtures.ErrUnsupported) {
			run.reduce("%s: %v", control.label, searchErr)
			continue
		}
		if searchErr != nil {
			t.Errorf("19f.8 %s: %v", control.label, searchErr)
			return searchErr
		}
		assessment, err := strictDASLLimitAssess(control, result, expected[direction])
		if err != nil {
			t.Errorf("19f.8 %s: %v", control.label, err)
			return err
		}
		run.record(control, result, assessment, expected[direction])
		for _, limit := range []int{1, 2} {
			probe := strictDASLLimitNewProbe(root, direction, limit)
			result, searchErr := strictDASLLimitSearch(ctx, t, probe, baselines)
			stateErr := strictDASLLimitCheckState(ctx, t, baselineState, home, protected, probe.label)
			if stateErr != nil {
				t.Errorf("%v", stateErr)
				return stateErr
			}
			if errors.Is(searchErr, fixtures.ErrUnsupported) {
				run.reduce("%s: %v", probe.label, searchErr)
				continue
			}
			if searchErr != nil {
				t.Errorf("19f.8 %s: %v", probe.label, searchErr)
				return searchErr
			}
			assessment, err := strictDASLLimitAssess(probe, result, expected[direction])
			if err != nil {
				t.Errorf("19f.8 %s: %v", probe.label, err)
				return err
			}
			run.record(probe, result, assessment, expected[direction])
		}
	}
	if run.meaningful == 0 {
		return harness.NotApplicablef("19f.8 no ordered cell returned a meaningful result; %d completed and %d reduced", run.completed, run.reduced)
	}
	t.Notef("19f.8 verified %d ordered cells with %d nonempty, %d complete, %d partial, and %d reduced", run.completed, run.meaningful, run.complete, run.partial, run.reduced)
	return nil
}

func registerStrictDASLLimit(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-dasl",
		Cases: []harness.Case{{
			ID: strictDASLLimitCaseID, Group: "strict-dasl", Kind: harness.Positive,
			Requires: []string{"DAV:basicsearch"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasDASL },
			SkipDetail: "DAV:basicsearch is not advertised",
			Run:        strictDASLLimitRunCase,
		}},
	})
}
