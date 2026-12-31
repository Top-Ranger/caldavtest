package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictDASLScopeCaseID = "19f.6-dasl-scope-depth-is-collection"

type strictDASLScopeFixture struct {
	path       string
	depth      int
	collection bool
}

type strictDASLScopeBaseline struct {
	node       *strictXMLNode
	collection bool
}

type strictDASLScopeProbe struct {
	label       string
	requestPath string
	scopeHref   string
	depth       string
	where       string
	want        map[string]bool
}

type strictDASLScopeRun struct {
	t       *harness.T
	full    int
	reduced int
}

func strictDASLScopeResourcetypeProperty() strictDASLProperty {
	return strictDASLProperty{name: strictPrincipalSearchProperty{space: davNamespace, local: "resourcetype", prefix: "D"}}
}

func strictDASLScopeWhere(collections bool) string {
	if collections {
		return `<D:is-collection/>`
	}
	return `<D:not><D:is-collection/></D:not>`
}

func strictDASLScopeBody(probe strictDASLScopeProbe) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:searchrequest xmlns:D="DAV:"><D:basicsearch><D:select><D:prop><D:resourcetype/></D:prop></D:select><D:from><D:scope><D:href>` + xmlEsc(probe.scopeHref) + `</D:href><D:depth>` + xmlEsc(probe.depth) + `</D:depth></D:scope></D:from><D:where>` + probe.where + `</D:where></D:basicsearch></D:searchrequest>`)
}

func strictDASLScopeAbsoluteHref(cl *client.Client, target string) (string, error) {
	root, err := url.Parse(cl.Root())
	if err != nil {
		return "", err
	}
	return root.ResolveReference(&url.URL{Path: strictDASLPath(target)}).String(), nil
}

func strictDASLScopeRelativeHref(requestPath, target string) (string, error) {
	base := strictDASLPath(requestPath)
	target = strictDASLPath(target)
	directory := path.Dir(base)
	prefix := directory + "/"
	if directory == "/" {
		prefix = "/"
	}
	if !strings.HasPrefix(target, prefix) {
		return "", fmt.Errorf("target %q is outside request directory %q", target, directory)
	}
	relative := strings.TrimPrefix(target, prefix)
	if relative == "" {
		return "", fmt.Errorf("empty relative scope for %q", target)
	}
	return relative, nil
}

func strictDASLScopeValidateHref(cl *client.Client, requestPath, raw, want string) error {
	base, err := url.Parse(cl.Root() + strictDASLPath(requestPath))
	if err != nil {
		return err
	}
	resolved, err := strictDASLResolveHREF(cl, &client.Response{URL: base}, raw)
	if err != nil {
		return err
	}
	if strictDASLPath(resolved) != strictDASLPath(want) {
		return fmt.Errorf("scope href %q resolved to %q, want %q", raw, resolved, want)
	}
	return nil
}

func strictDASLScopeReadBaseline(ctx context.Context, t *harness.T, fixturesOut []strictDASLScopeFixture) (map[string]strictDASLScopeBaseline, error) {
	baseline := map[string]strictDASLScopeBaseline{}
	property := strictDASLScopeResourcetypeProperty()
	for _, fixture := range fixturesOut {
		response, err := t.Fixtures.Request(ctx, "PROPFIND", fixture.path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
		if err != nil {
			return nil, err
		}
		if response.Status != http.StatusMultiStatus {
			return nil, fmt.Errorf("19f.6 baseline PROPFIND %s returned HTTP %d", fixture.path, response.Status)
		}
		target, err := strictDASLSingleResponse(t.Client, response, fixture.path)
		if err != nil {
			return nil, err
		}
		value, err := strictDASLResponseValue(target, property)
		if err != nil {
			return nil, fmt.Errorf("19f.6 baseline %s: %w", fixture.path, err)
		}
		if value.status != http.StatusOK || value.node == nil {
			return nil, fmt.Errorf("19f.6 baseline %s resourcetype returned HTTP %d", fixture.path, value.status)
		}
		collection := strictXMLFirst(value.node, davNamespace, "collection") != nil
		if collection != fixture.collection {
			return nil, fmt.Errorf("19f.6 fixture %s collection = %v, want %v", fixture.path, collection, fixture.collection)
		}
		baseline[strictDASLPath(fixture.path)] = strictDASLScopeBaseline{node: value.node, collection: collection}
	}
	return baseline, nil
}

func strictDASLScopeDepthValue(depth string) int {
	if depth == "infinity" {
		return 1<<30 - 1
	}
	if depth == "1" {
		return 1
	}
	return 0
}

func strictDASLScopeProbes(cl *client.Client, root, nested string, fixturesOut []strictDASLScopeFixture, baseline map[string]strictDASLScopeBaseline) ([]strictDASLScopeProbe, error) {
	var probes []strictDASLScopeProbe
	for _, target := range []string{root, nested} {
		for _, depth := range []string{"0", "1", "infinity"} {
			for _, form := range []string{"absolute", "relative"} {
				scopeHref, err := strictDASLScopeAbsoluteHref(cl, target)
				if form == "relative" {
					scopeHref, err = strictDASLScopeRelativeHref(root, target)
				}
				if err != nil {
					return nil, err
				}
				if err := strictDASLScopeValidateHref(cl, root, scopeHref, target); err != nil {
					return nil, err
				}
				for _, collections := range []bool{true, false} {
					want := map[string]bool{}
					for _, fixture := range fixturesOut {
						inScope := strictDASLPath(fixture.path) == strictDASLPath(target)
						if strictDASLPath(target) == strictDASLPath(root) {
							inScope = fixture.depth <= strictDASLScopeDepthValue(depth)
						}
						key := strictDASLPath(fixture.path)
						if inScope && baseline[key].collection == collections {
							want[key] = true
						}
					}
					filter := "non-collections"
					if collections {
						filter = "collections"
					}
					probes = append(probes, strictDASLScopeProbe{
						label:       fmt.Sprintf("target %s depth %s %s %s", target, depth, form, filter),
						requestPath: root, scopeHref: scopeHref, depth: depth,
						where: strictDASLScopeWhere(collections), want: want,
					})
				}
			}
		}
	}
	return probes, nil
}

func strictDASLScopeSearch(ctx context.Context, t *harness.T, probe strictDASLScopeProbe, baseline map[string]strictDASLScopeBaseline) (strictDASLResult, bool, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "SEARCH", probe.requestPath, strictDASLScopeBody(probe), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictDASLResult{}, false, err
	}
	if response.Status != http.StatusMultiStatus {
		return strictDASLResult{}, false, fmt.Errorf("SEARCH returned HTTP %d", response.Status)
	}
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
			if code == 507 && href == strictDASLPath(probe.requestPath) {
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

func (run *strictDASLScopeRun) reduce(format string, args ...any) {
	run.reduced++
	run.t.Notef("19f.6 reduced: "+format, args...)
}

func strictDASLScopeReduceError(err error) error {
	if errors.Is(err, fixtures.ErrUnsupported) {
		return harness.NotApplicablef("19f.6 %v", err)
	}
	return err
}

func strictDASLScopeRunCase(ctx context.Context, t *harness.T) (runErr error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	original := strictLiveMembers(ctx, t, home, "19f.6 original home")
	if original == nil {
		return fmt.Errorf("19f.6 original home is unavailable")
	}
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	sentinel := t.Fixtures.HomePath(home, "strict-dasl-scope-sentinel.txt")
	sentinelBody := "strict-dasl-scope-sentinel"
	sentinelCreated := false
	defer func() {
		if sentinelCreated {
			response, err := t.Fixtures.GET(cleanupCtx, sentinel)
			if err != nil {
				t.Errorf("19f.6 sentinel GET: %v", err)
			} else if response.Status != http.StatusOK || string(response.Body) != sentinelBody {
				t.Errorf("19f.6 unrelated sentinel changed: HTTP %d body %q", response.Status, response.Body)
			}
		}
		if errs := t.Fixtures.Cleanup(cleanupCtx); len(errs) != 0 && runErr == nil {
			runErr = fmt.Errorf("19f.6 explicit cleanup: %v", errs)
		}
		if members := strictLiveMembers(cleanupCtx, t, home, "19f.6 restored home"); !strictHrefSetEqual(members, original) {
			t.Errorf("19f.6 restored home members = %v, want original %v", members, original)
		}
	}()
	if err := putText(ctx, t, sentinel, sentinelBody); err != nil {
		return err
	}
	sentinelCreated = true
	root := mkDavCol(ctx, t, "strict-dasl-scope")
	childCollection := root + "/child-collection"
	deepCollection := childCollection + "/deep-collection"
	if err := t.Fixtures.MKCOL(ctx, childCollection); err != nil {
		return err
	}
	if err := t.Fixtures.MKCOL(ctx, deepCollection); err != nil {
		return err
	}
	childFile := root + "/child.txt"
	nestedFile := childCollection + "/nested.txt"
	deepFile := deepCollection + "/deep.txt"
	for _, fixture := range []struct {
		path string
		body string
	}{{childFile, "child"}, {nestedFile, "nested"}, {deepFile, "deep"}} {
		if err := putText(ctx, t, fixture.path, fixture.body); err != nil {
			return err
		}
	}
	fixturesOut := []strictDASLScopeFixture{
		{path: root, depth: 0, collection: true},
		{path: childCollection, depth: 1, collection: true},
		{path: childFile, depth: 1, collection: false},
		{path: nestedFile, depth: 2, collection: false},
		{path: deepCollection, depth: 2, collection: true},
		{path: deepFile, depth: 3, collection: false},
	}
	expectedMembers := append(append([]string(nil), original...), strictDASLPath(sentinel), strictDASLPath(root))
	if members := strictLiveMembers(ctx, t, home, "19f.6 generated home"); !strictHrefSetEqual(members, expectedMembers) {
		t.Errorf("19f.6 generated home members = %v, want %v", members, expectedMembers)
		return fmt.Errorf("19f.6 generated home membership differs")
	}
	baseline, err := strictDASLScopeReadBaseline(ctx, t, fixturesOut)
	if err != nil {
		return strictDASLScopeReduceError(err)
	}
	probes, err := strictDASLScopeProbes(t.Client, root, nestedFile, fixturesOut, baseline)
	if err != nil {
		return strictDASLScopeReduceError(err)
	}
	run := &strictDASLScopeRun{t: t}
	for _, probe := range probes {
		result, truncated, err := strictDASLScopeSearch(ctx, t, probe, baseline)
		if truncated {
			run.reduce("%s encountered result truncation assigned to 19f.8", probe.label)
			continue
		}
		if errors.Is(err, fixtures.ErrUnsupported) {
			run.reduce("%s: %v", probe.label, err)
			continue
		}
		if err != nil {
			t.Errorf("19f.6 %s: %v", probe.label, err)
			return err
		}
		if err := strictDASLRequireSet(result, probe.want); err != nil {
			t.Errorf("19f.6 %s: %v", probe.label, err)
			return err
		}
		run.full++
	}
	if run.full == 0 {
		return harness.NotApplicablef("19f.6 no scope cell completed; %d reduced", run.reduced)
	}
	t.Notef("19f.6 verified %d scope cells with %d reduced", run.full, run.reduced)
	return nil
}

func registerStrictDASLScope(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-dasl",
		Cases: []harness.Case{{
			ID: strictDASLScopeCaseID, Group: "strict-dasl", Kind: harness.Positive,
			Requires: []string{"DAV:basicsearch"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasDASL },
			SkipDetail: "DAV:basicsearch is not advertised",
			Run:        strictDASLScopeRunCase,
		}},
	})
}
