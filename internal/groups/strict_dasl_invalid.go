package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictDASLInvalidCaseID = "19f.7-dasl-scope-grammar-preconditions"
const strictDASLInvalidGrammarSpace = "urn:caldavtest:invalid-grammar-19f-7"
const strictDASLInvalidGrammarLocal = "unsupported"

type strictDASLInvalidScope struct {
	href  string
	depth string
}

type strictDASLInvalidSnapshot struct {
	members map[string][]string
	bodies  map[string]string
}

type strictDASLInvalidRun struct {
	t        *harness.T
	full     int
	reduced  int
	controls int
}

func strictDASLInvalidBasicsearchBody(scopes []strictDASLInvalidScope) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?><D:searchrequest xmlns:D="DAV:"><D:basicsearch><D:select><D:prop><D:resourcetype/></D:prop></D:select><D:from>`)
	for _, scope := range scopes {
		body.WriteString(`<D:scope><D:href>` + xmlEsc(scope.href) + `</D:href><D:depth>` + xmlEsc(scope.depth) + `</D:depth></D:scope>`)
	}
	body.WriteString(`</D:from><D:where><D:is-collection/></D:where></D:basicsearch></D:searchrequest>`)
	return []byte(body.String())
}

func strictDASLInvalidGrammarBody() []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:searchrequest xmlns:D="DAV:" xmlns:X="` + strictDASLInvalidGrammarSpace + `"><X:` + strictDASLInvalidGrammarLocal + `/></D:searchrequest>`)
}

func strictDASLInvalidSend(ctx context.Context, t *harness.T, requestPath string, body []byte) (*client.Response, error) {
	return t.Fixtures.RequestNoRedirect(ctx, "SEARCH", requestPath, body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
}

func strictDASLInvalidResult(t *harness.T, response *client.Response, requestPath string, baseline map[string]strictDASLScopeBaseline) (strictDASLResult, bool, error) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictDASLResult{}, false, err
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		return strictDASLResult{}, false, fmt.Errorf("SEARCH response root is not DAV:multistatus")
	}
	result := strictDASLResult{responses: map[string]*strictXMLNode{}}
	truncated := false
	property := strictDASLScopeResourcetypeProperty()
	for _, target := range strictXMLChildren(root, davNamespace, "response") {
		hrefs := strictXMLChildren(target, davNamespace, "href")
		if len(hrefs) != 1 || strings.TrimSpace(strictXMLText(hrefs[0])) == "" {
			return strictDASLResult{}, false, fmt.Errorf("SEARCH response requires one nonempty href")
		}
		resolved, err := strictDASLResolveHREF(t.Client, response, strictXMLText(hrefs[0]))
		if err != nil {
			return strictDASLResult{}, false, err
		}
		href := strictDASLPath(resolved)
		if statusNode := strictXMLFirst(target, davNamespace, "status"); statusNode != nil {
			code, err := dav.StatusCode(strictXMLText(statusNode))
			if err != nil {
				return strictDASLResult{}, false, err
			}
			if code == 507 && href == strictDASLPath(requestPath) {
				truncated = true
				continue
			}
			return strictDASLResult{}, false, fmt.Errorf("SEARCH response %s has response-level status %q instead of propstat", href, strictXMLText(statusNode))
		}
		if result.responses[href] != nil {
			return strictDASLResult{}, false, fmt.Errorf("SEARCH returned duplicate href %s", href)
		}
		if len(strictXMLChildren(target, davNamespace, "propstat")) == 0 {
			return strictDASLResult{}, false, fmt.Errorf("SEARCH response %s omitted DAV:propstat", href)
		}
		expected, ok := baseline[href]
		if !ok {
			return strictDASLResult{}, false, fmt.Errorf("SEARCH returned unexpected href %s", href)
		}
		value, err := strictDASLResponseValue(target, property)
		if err != nil {
			return strictDASLResult{}, false, fmt.Errorf("SEARCH response %s: %w", href, err)
		}
		if value.status != http.StatusOK || value.node == nil {
			return strictDASLResult{}, false, fmt.Errorf("SEARCH response %s resourcetype returned HTTP %d", href, value.status)
		}
		if !strictNotificationXMLEqual(value.node, expected.node) {
			return strictDASLResult{}, false, fmt.Errorf("SEARCH response %s changed DAV:resourcetype", href)
		}
		result.order = append(result.order, href)
		result.responses[href] = target
	}
	return result, truncated, nil
}

func strictDASLInvalidPrecondition(t *harness.T, response *client.Response, condition, label string) error {
	if response.Status < 400 || response.Status > 499 {
		return fmt.Errorf("%s returned HTTP %d, want an appropriate 4xx precondition failure", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return fmt.Errorf("%s returned HTTP %d with malformed error XML: %w", label, response.Status, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "error" {
		return fmt.Errorf("%s returned HTTP %d without a top-level DAV:error", label, response.Status)
	}
	conditions := strictXMLChildren(root, davNamespace, condition)
	if len(conditions) != 1 {
		return fmt.Errorf("%s returned HTTP %d with %d direct DAV:%s conditions, want one", label, response.Status, len(conditions), condition)
	}
	for _, child := range root.Children {
		if child.Name.Space == davNamespace && (child.Name.Local == "response" || child.Name.Local == "multistatus") {
			return fmt.Errorf("%s returned search result content outside its precondition", label)
		}
	}
	t.Notef("19f.7 %s returned HTTP %d with direct DAV:%s and no search results", label, response.Status, condition)
	return nil
}

func strictDASLInvalidGrammarInProperty(property *strictXMLNode) (bool, error) {
	for _, supported := range strictXMLChildren(property, davNamespace, "supported-query-grammar") {
		grammar := strictXMLFirst(supported, davNamespace, "grammar")
		if grammar == nil || len(grammar.Children) == 0 {
			return false, fmt.Errorf("supported-query-grammar has an empty grammar")
		}
		name := grammar.Children[0].Name
		if name.Space == strictDASLInvalidGrammarSpace && name.Local == strictDASLInvalidGrammarLocal {
			return true, nil
		}
	}
	return false, nil
}

func strictDASLInvalidGrammarAdvertised(ctx context.Context, t *harness.T, root string) (bool, bool, error) {
	response, err := t.Fixtures.Request(ctx, "PROPFIND", root, dav.PropfindBody(false, "<D:supported-query-grammar-set/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return false, false, err
	}
	if response.Status != http.StatusMultiStatus {
		return false, false, fmt.Errorf("grammar PROPFIND returned HTTP %d", response.Status)
	}
	target, err := strictDASLSingleResponse(t.Client, response, root)
	if err != nil {
		return false, false, err
	}
	property := strictXMLProperty(target, davNamespace, "supported-query-grammar-set", http.StatusOK)
	if property == nil {
		return false, false, nil
	}
	basic, _, err := strictDASLParseGrammarSet(target)
	if err != nil {
		return false, false, err
	}
	if !basic {
		return false, false, fmt.Errorf("supported-query-grammar-set omitted DAV:basicsearch")
	}
	advertised, err := strictDASLInvalidGrammarInProperty(property)
	return advertised, true, err
}

func strictDASLInvalidTakeSnapshot(ctx context.Context, t *harness.T, home, rootA, rootB, sentinel, fileA, fileB string) (strictDASLInvalidSnapshot, error) {
	snapshot := strictDASLInvalidSnapshot{members: map[string][]string{}, bodies: map[string]string{}}
	for _, collection := range []string{home, rootA, rootB} {
		members := strictLiveMembers(ctx, t, collection, "19f.7 state snapshot")
		if members == nil {
			return strictDASLInvalidSnapshot{}, fmt.Errorf("state snapshot PROPFIND %s failed", collection)
		}
		snapshot.members[strictDASLPath(collection)] = members
	}
	for _, resource := range []string{sentinel, fileA, fileB} {
		response, err := t.Fixtures.GET(ctx, resource)
		if err != nil {
			return strictDASLInvalidSnapshot{}, err
		}
		if response.Status != http.StatusOK {
			return strictDASLInvalidSnapshot{}, fmt.Errorf("state snapshot GET %s returned HTTP %d", resource, response.Status)
		}
		snapshot.bodies[strictDASLPath(resource)] = string(response.Body)
	}
	return snapshot, nil
}

func strictDASLInvalidCheckState(ctx context.Context, t *harness.T, baseline strictDASLInvalidSnapshot, home, rootA, rootB, sentinel, fileA, fileB, label string) error {
	actual, err := strictDASLInvalidTakeSnapshot(ctx, t, home, rootA, rootB, sentinel, fileA, fileB)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, baseline) {
		t.Errorf("19f.7 %s changed membership or content: before %+v after %+v", label, baseline, actual)
		return fmt.Errorf("19f.7 %s changed protected state", label)
	}
	return nil
}

func (run *strictDASLInvalidRun) reduce(format string, args ...any) {
	run.reduced++
	run.t.Notef("19f.7 reduced: "+format, args...)
}

func strictDASLInvalidReduceError(err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return harness.NotApplicablef("19f.7 %v", err)
	}
	return err
}

func strictDASLInvalidRunCase(ctx context.Context, t *harness.T) (runErr error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	original := strictLiveMembers(ctx, t, home, "19f.7 original home")
	if original == nil {
		return fmt.Errorf("19f.7 original home is unavailable")
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	sentinel := t.Fixtures.HomePath(home, "strict-dasl-invalid-sentinel.txt")
	sentinelBody := "strict-dasl-invalid-sentinel"
	sentinelCreated := false
	defer func() {
		if sentinelCreated {
			response, err := t.Fixtures.GET(cleanupCtx, sentinel)
			if err != nil {
				t.Errorf("19f.7 sentinel GET: %v", err)
			} else if response.Status != http.StatusOK || string(response.Body) != sentinelBody {
				t.Errorf("19f.7 unrelated sentinel changed: HTTP %d body %q", response.Status, response.Body)
			}
		}
		if errs := t.Fixtures.Cleanup(cleanupCtx); len(errs) != 0 && runErr == nil {
			runErr = fmt.Errorf("19f.7 explicit cleanup: %v", errs)
		}
		if members := strictLiveMembers(cleanupCtx, t, home, "19f.7 restored home"); !strictHrefSetEqual(members, original) {
			t.Errorf("19f.7 restored home members = %v, want original %v", members, original)
		}
	}()
	if err := putText(ctx, t, sentinel, sentinelBody); err != nil {
		return err
	}
	sentinelCreated = true
	rootA := mkDavCol(ctx, t, "strict-dasl-invalid-a")
	rootB := mkDavCol(ctx, t, "strict-dasl-invalid-b")
	fileA := rootA + "/a.txt"
	fileB := rootB + "/b.txt"
	if err := putText(ctx, t, fileA, "alpha"); err != nil {
		return err
	}
	if err := putText(ctx, t, fileB, "beta"); err != nil {
		return err
	}
	expectedMembers := append(append([]string(nil), original...), strictDASLPath(sentinel), strictDASLPath(rootA), strictDASLPath(rootB))
	if members := strictLiveMembers(ctx, t, home, "19f.7 generated home"); !strictHrefSetEqual(members, expectedMembers) {
		t.Errorf("19f.7 generated home members = %v, want %v", members, expectedMembers)
		return fmt.Errorf("19f.7 generated home membership differs")
	}
	fixturesOut := []strictDASLScopeFixture{
		{path: rootA, depth: 0, collection: true},
		{path: rootB, depth: 0, collection: true},
		{path: fileA, depth: 1, collection: false},
		{path: fileB, depth: 1, collection: false},
	}
	baseline, err := strictDASLScopeReadBaseline(ctx, t, fixturesOut)
	if err != nil {
		return strictDASLInvalidReduceError(err)
	}
	grammarAdvertised, grammarAvailable, err := strictDASLInvalidGrammarAdvertised(ctx, t, rootA)
	if err != nil {
		return strictDASLInvalidReduceError(err)
	}
	state, err := strictDASLInvalidTakeSnapshot(ctx, t, home, rootA, rootB, sentinel, fileA, fileB)
	if err != nil {
		return strictDASLInvalidReduceError(err)
	}
	run := &strictDASLInvalidRun{t: t}
	absoluteA, err := strictDASLScopeAbsoluteHref(t.Client, rootA)
	if err != nil {
		return err
	}
	absoluteB, err := strictDASLScopeAbsoluteHref(t.Client, rootB)
	if err != nil {
		return err
	}
	controls := []strictDASLScopeProbe{
		{label: "single scope A", requestPath: rootA, scopeHref: absoluteA, depth: "0", where: strictDASLScopeWhere(true), want: map[string]bool{strictDASLPath(rootA): true}},
		{label: "single scope B", requestPath: rootB, scopeHref: absoluteB, depth: "0", where: strictDASLScopeWhere(true), want: map[string]bool{strictDASLPath(rootB): true}},
	}
	for _, control := range controls {
		result, truncated, controlErr := strictDASLScopeSearch(ctx, t, control, baseline)
		stateErr := strictDASLInvalidCheckState(ctx, t, state, home, rootA, rootB, sentinel, fileA, fileB, control.label)
		if stateErr != nil {
			return stateErr
		}
		if truncated {
			return harness.NotApplicablef("19f.7 %s was truncated before a valid control completed", control.label)
		}
		if controlErr != nil {
			if errors.Is(controlErr, fixtures.ErrUnsupported) {
				return harness.NotApplicablef("19f.7 %s: %v", control.label, controlErr)
			}
			t.Errorf("19f.7 valid control %s: %v", control.label, controlErr)
			return controlErr
		}
		if err := strictDASLRequireSet(result, control.want); err != nil {
			t.Errorf("19f.7 valid control %s: %v", control.label, err)
			return err
		}
		run.controls++
	}
	combinedBody := strictDASLInvalidBasicsearchBody([]strictDASLInvalidScope{{href: absoluteA, depth: "0"}, {href: absoluteB, depth: "0"}})
	combined, err := strictDASLInvalidSend(ctx, t, rootA, combinedBody)
	if err != nil {
		return err
	}
	if err := strictDASLInvalidCheckState(ctx, t, state, home, rootA, rootB, sentinel, fileA, fileB, "multiple scopes"); err != nil {
		return err
	}
	if combined.Status == http.StatusMultiStatus {
		result, truncated, resultErr := strictDASLInvalidResult(t, combined, rootA, baseline)
		if truncated {
			run.reduce("multiple-scope control was truncated and is assigned to 19f.8")
		} else if errors.Is(resultErr, fixtures.ErrUnsupported) {
			run.reduce("multiple-scope control: %v", resultErr)
		} else if resultErr != nil {
			t.Errorf("19f.7 multiple-scope control: %v", resultErr)
			return resultErr
		} else {
			want := map[string]bool{strictDASLPath(rootA): true, strictDASLPath(rootB): true}
			if err := strictDASLRequireSet(result, want); err != nil {
				t.Errorf("19f.7 multiple-scope control: %v", err)
				return err
			}
			run.reduce("server accepted multiple scopes with the exact union; refusal coverage is not applicable")
		}
	} else {
		if err := strictDASLInvalidPrecondition(t, combined, "search-multiple-scope-supported", "multiple scopes"); err != nil {
			t.Errorf("19f.7 %v", err)
			return err
		}
		run.full++
	}
	invalidBody := strictDASLInvalidBasicsearchBody([]strictDASLInvalidScope{{href: absoluteA, depth: "2"}})
	invalid, err := strictDASLInvalidSend(ctx, t, rootA, invalidBody)
	if err != nil {
		return err
	}
	if err := strictDASLInvalidCheckState(ctx, t, state, home, rootA, rootB, sentinel, fileA, fileB, "invalid depth"); err != nil {
		return err
	}
	if err := strictDASLInvalidPrecondition(t, invalid, "search-scope-valid", "invalid depth"); err != nil {
		t.Errorf("19f.7 %v", err)
		return err
	}
	run.full++
	if !grammarAvailable {
		run.reduce("supported-query-grammar-set is unavailable; unsupported-grammar coverage is reduced")
	} else if grammarAdvertised {
		run.reduce("test grammar is advertised; unsupported-grammar coverage is not applicable")
	} else {
		grammar, err := strictDASLInvalidSend(ctx, t, rootA, strictDASLInvalidGrammarBody())
		if err != nil {
			return err
		}
		if err := strictDASLInvalidCheckState(ctx, t, state, home, rootA, rootB, sentinel, fileA, fileB, "unsupported grammar"); err != nil {
			return err
		}
		if err := strictDASLInvalidPrecondition(t, grammar, "search-grammar-supported", "unsupported grammar"); err != nil {
			t.Errorf("19f.7 %v", err)
			return err
		}
		run.full++
	}
	if run.full == 0 {
		return harness.NotApplicablef("19f.7 no negative precondition completed; %d reduced", run.reduced)
	}
	t.Notef("19f.7 verified %d negative preconditions with %d reduced and %d valid controls", run.full, run.reduced, run.controls)
	return nil
}

func registerStrictDASLInvalid(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-dasl",
		Cases: []harness.Case{{
			ID: strictDASLInvalidCaseID, Group: "strict-dasl", Kind: harness.Negative,
			Requires: []string{"DAV:basicsearch"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasDASL },
			SkipDetail: "DAV:basicsearch is not advertised",
			Run:        strictDASLInvalidRunCase,
		}},
	})
}
