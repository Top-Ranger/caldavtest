package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

const strictVersionGraphCaseID = "19c.12-version-tree-subgraph-reports"

type strictVersionGraphState struct {
	home             string
	homeBaseline     map[string]string
	root             string
	target           string
	sentinel         string
	sentinelBody     []byte
	sentinelType     string
	paths            []string
	prefixes         []string
	history          string
	versions         []string
	targetBody       string
	targetColor      string
	vcCreated        bool
	started          bool
	completed        int
	cleaned          bool
	cleanupAttempted bool
}

type strictVersionGraphExpectation struct {
	label                  string
	current                string
	versions               []string
	root                   string
	predecessors           map[string][]string
	successors             map[string][]string
	bodies                 map[string]string
	colors                 map[string]string
	checkedOut             bool
	controlledPredecessors []string
	controlledBody         string
	controlledColor        string
}

type strictVersionGraphVersionSnapshot struct {
	name         string
	history      string
	resourceType string
	color        string
	body         string
	predecessors []string
	successors   []string
}

type strictVersionGraphSnapshot struct {
	controlledCurrent      string
	controlledHistory      string
	controlledType         string
	controlledColor        string
	controlledBody         string
	controlledCheckedOut   bool
	controlledPredecessors []string
	historyRoot            string
	historyType            string
	historyColor           string
	historyVersions        []string
	versions               map[string]strictVersionGraphVersionSnapshot
}

type strictVersionGraphHTTPError struct {
	label   string
	status  int
	allowed []int
}

func (e *strictVersionGraphHTTPError) Error() string {
	return fmt.Sprintf("%s returned HTTP %d, want %v", e.label, e.status, e.allowed)
}

func strictVersionGraphFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictVersionGraphChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictVersionGraphNewState(ctx context.Context, t *harness.T) (*strictVersionGraphState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.12 original home membership")
	if err != nil {
		return nil, err
	}
	return &strictVersionGraphState{home: home, homeBaseline: baseline, sentinelBody: []byte("version-graph-original-sentinel"), targetBody: "v1", targetColor: "blue"}, nil
}

func strictVersionGraphAddCollection(ctx context.Context, t *harness.T, state *strictVersionGraphState, path string) error {
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictVersionGraphAddFile(ctx context.Context, t *harness.T, state *strictVersionGraphState, path string, body []byte) error {
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictVersionGraphPreflight(ctx context.Context, t *harness.T, state *strictVersionGraphState) error {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:options xmlns:D="DAV:"><D:version-history-collection-set/></D:options>`)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", strings.TrimPrefix(state.target, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.12 version-history OPTIONS preflight", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictACEvaluationSkipf("version-history OPTIONS returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK {
		return strictVersionGraphFail(t, "19c.12 version-history OPTIONS", fmt.Errorf("returned HTTP %d, want 200", response.Status))
	}
	tokens := davTokens(response.Headers)
	for _, token := range []string{"version-control", "checkout-in-place", "version-history"} {
		if !hasToken(tokens, token) {
			return strictACEvaluationSkipf("target OPTIONS omits DAV:%s", token)
		}
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictVersionGraphFail(t, "19c.12 version-history OPTIONS", fmt.Errorf("malformed response XML: %v", err))
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "options-response" {
		return strictVersionGraphFail(t, "19c.12 version-history OPTIONS", fmt.Errorf("response root is not DAV:options-response"))
	}
	sets := strictXMLChildren(root, davNamespace, "version-history-collection-set")
	if len(sets) != 1 {
		return strictVersionGraphFail(t, "19c.12 version-history OPTIONS", fmt.Errorf("version-history-collection-set count = %d, want one", len(sets)))
	}
	base := response.URL
	if base == nil {
		base, err = strictVersionLifecycleResourceBase(t.Client, state.target)
		if err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, child := range sets[0].Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || len(child.Children) != 0 || strings.TrimSpace(child.Text) == "" {
			return strictVersionGraphFail(t, "19c.12 version-history OPTIONS", fmt.Errorf("invalid version-history-collection-set href"))
		}
		resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, child.Text)
		if err != nil {
			return strictVersionGraphFail(t, "19c.12 version-history OPTIONS", err)
		}
		if !sameOrigin {
			continue
		}
		prefix := strictPrincipalMatchPath(resolved.EscapedPath())
		if !seen[prefix] {
			seen[prefix] = true
			state.prefixes = append(state.prefixes, prefix)
		}
	}
	if len(state.prefixes) == 0 {
		return strictACEvaluationSkipf("no same-origin version-history collection was advertised")
	}
	baseline, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.12 versionable baseline", "checked-in", "checked-out", "version-history")
	if err != nil {
		return err
	}
	for _, property := range []string{"checked-in", "checked-out", "version-history"} {
		_, status, err := strictVersionLifecycleRequireProperty(baseline.target, davNamespace, property, http.StatusOK, http.StatusNotFound)
		if err != nil {
			return err
		}
		if status == http.StatusOK {
			return strictACEvaluationSkipf("generated target already exposes DAV:%s", property)
		}
	}
	color, err := strictVersionLifecycleColor(baseline)
	if err != nil {
		return err
	}
	if color != state.targetColor {
		return strictVersionGraphFail(t, "19c.12 versionable baseline", fmt.Errorf("color = %q, want %q", color, state.targetColor))
	}
	return strictACEvaluationExpectGET(ctx, t, state.target, []byte(state.targetBody), true, "19c.12 versionable baseline GET")
}

func strictVersionGraphMethod(ctx context.Context, t *harness.T, path, method, label, responseLocal string, body []byte, allowed ...int) (*client.Response, error) {
	headers := map[string]string{}
	if len(body) != 0 {
		headers["Content-Type"] = "application/xml; charset=utf-8"
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, strings.TrimPrefix(path, "/"), body, headers)
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	matched := false
	for _, status := range allowed {
		if response.Status == status {
			matched = true
			break
		}
	}
	if !matched {
		return response, &strictVersionGraphHTTPError{label: label, status: response.Status, allowed: allowed}
	}
	if responseLocal != "" {
		if err := strictVersionLifecycleResponseBody(response, responseLocal); err != nil {
			return response, strictVersionGraphFail(t, label, err)
		}
	}
	if method == "CHECKOUT" || method == "CHECKIN" {
		strictExpectNoCache(t, label, response)
	}
	return response, nil
}

func strictVersionGraphLocation(t *harness.T, state *strictVersionGraphState, response *client.Response) (string, error) {
	location := strings.TrimSpace(response.Headers.Get("Location"))
	parsed, err := url.Parse(location)
	if location == "" || err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", strictVersionGraphFail(t, "19c.12 CHECKIN Location", fmt.Errorf("Location = %q, want an absolute HTTP(S) URL", location))
	}
	base := response.URL
	if base == nil {
		base, err = strictVersionLifecycleResourceBase(t.Client, state.target)
		if err != nil {
			return "", err
		}
	}
	resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, location)
	if err != nil {
		return "", strictVersionGraphFail(t, "19c.12 CHECKIN Location", err)
	}
	if !sameOrigin {
		return "", strictACEvaluationSkipf("cross-origin CHECKIN Location %q was not dereferenced", location)
	}
	path := strictPrincipalMatchPath(resolved.EscapedPath())
	if path == state.target || path == state.history {
		return "", strictVersionGraphFail(t, "19c.12 CHECKIN Location", fmt.Errorf("new version URL %s reused a lifecycle URL", path))
	}
	for _, existing := range state.versions {
		if path == existing {
			return "", strictVersionGraphFail(t, "19c.12 CHECKIN Location", fmt.Errorf("new version URL %s reused an existing version", path))
		}
	}
	if !strictVersionLifecyclePrefixMatch(path, state.prefixes) {
		return "", strictACEvaluationSkipf("new version URL %s is outside the preflighted same-origin collections", path)
	}
	return path, nil
}

func strictVersionGraphPut(ctx context.Context, t *harness.T, state *strictVersionGraphState, body, color string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", strings.TrimPrefix(state.target, "/"), []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.12 checked-out PUT", response)
	if response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		return strictVersionGraphFail(t, "19c.12 checked-out PUT", fmt.Errorf("returned HTTP %d, want 200/201/204", response.Status))
	}
	if !strictSetDeadProperty(ctx, t, state.target, "color", color) {
		return fmt.Errorf("19c.12 checked-out dead-property update failed")
	}
	state.targetBody = body
	state.targetColor = color
	return nil
}

func strictVersionGraphInitialHistory(ctx context.Context, t *harness.T, state *strictVersionGraphState) error {
	if _, err := strictVersionGraphMethod(ctx, t, state.target, "VERSION-CONTROL", "19c.12 initial VERSION-CONTROL", "version-control-response", nil, http.StatusOK, http.StatusCreated); err != nil {
		return err
	}
	state.vcCreated = true
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.12 initial checked-in resource", "checked-in", "checked-out", "version-history")
	if err != nil {
		return err
	}
	oldPath, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
		return err
	}
	history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return err
	}
	if oldPath == state.target || history == state.target || oldPath == history {
		return strictVersionGraphFail(t, "19c.12 initial VERSION-CONTROL", fmt.Errorf("initial version and history URLs must be distinct from the target and each other"))
	}
	if !strictVersionLifecyclePrefixMatch(oldPath, state.prefixes) || !strictVersionLifecyclePrefixMatch(history, state.prefixes) {
		return strictACEvaluationSkipf("initial version or history is outside the preflighted same-origin collections")
	}
	state.history = history
	state.versions = []string{oldPath}
	if _, err := strictVersionGraphMethod(ctx, t, state.target, "CHECKOUT", "19c.12 linear CHECKOUT", "checkout-response", nil, http.StatusOK, http.StatusNoContent); err != nil {
		return err
	}
	if err := strictVersionGraphPut(ctx, t, state, "v2", "red"); err != nil {
		return err
	}
	checkin, err := strictVersionGraphMethod(ctx, t, state.target, "CHECKIN", "19c.12 linear CHECKIN", "checkin-response", nil, http.StatusOK, http.StatusCreated)
	if err != nil {
		return err
	}
	newPath, err := strictVersionGraphLocation(t, state, checkin)
	if err != nil {
		return err
	}
	state.versions = append(state.versions, newPath)
	return nil
}

func strictVersionGraphNewExpectation(state *strictVersionGraphState, label string, checkedOut bool, controlledPredecessors []string) *strictVersionGraphExpectation {
	expectation := &strictVersionGraphExpectation{
		label: label, versions: append([]string(nil), state.versions...), root: state.versions[0], current: state.versions[len(state.versions)-1],
		predecessors: map[string][]string{}, successors: map[string][]string{}, bodies: map[string]string{}, colors: map[string]string{},
		checkedOut: checkedOut, controlledPredecessors: append([]string{}, controlledPredecessors...), controlledBody: state.targetBody, controlledColor: state.targetColor,
	}
	for index, path := range state.versions {
		expectation.predecessors[path] = []string{}
		expectation.successors[path] = []string{}
		expectation.bodies[path] = "v2"
		expectation.colors[path] = "red"
		if index == 0 {
			expectation.bodies[path] = "v1"
			expectation.colors[path] = "blue"
		}
		if index > 0 {
			predecessor := state.versions[index-1]
			if index == 2 {
				predecessor = state.versions[0]
			}
			expectation.predecessors[path] = []string{predecessor}
			expectation.successors[predecessor] = append(expectation.successors[predecessor], path)
		}
	}
	return expectation
}

func strictVersionGraphReadControlled(ctx context.Context, t *harness.T, state *strictVersionGraphState, expectation *strictVersionGraphExpectation) (strictVersionGraphSnapshot, error) {
	snapshot := strictVersionGraphSnapshot{}
	properties := []string{"checked-in", "checked-out", "version-history"}
	if expectation.checkedOut {
		properties = append(properties, "predecessor-set")
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.12 "+expectation.label+" controlled resource", properties...)
	if err != nil {
		return snapshot, err
	}
	if expectation.checkedOut {
		if err := strictVersionLifecycleAbsent(resource, "checked-in"); err != nil {
			return snapshot, err
		}
		current, err := strictVersionLifecycleHref(t.Client, resource, "checked-out")
		if err != nil {
			return snapshot, err
		}
		snapshot.controlledCurrent = current
		snapshot.controlledCheckedOut = true
		predecessors, err := strictVersionLifecycleHrefs(t.Client, resource, "predecessor-set")
		if err != nil {
			return snapshot, err
		}
		snapshot.controlledPredecessors = predecessors
	} else {
		current, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
		if err != nil {
			return snapshot, err
		}
		snapshot.controlledCurrent = current
		if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
			return snapshot, err
		}
		snapshot.controlledPredecessors = []string{}
	}
	history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return snapshot, err
	}
	snapshot.controlledHistory = history
	snapshot.controlledType, err = strictVersionLifecycleResourceType(resource)
	if err != nil {
		return snapshot, err
	}
	snapshot.controlledColor, err = strictVersionLifecycleColor(resource)
	if err != nil {
		return snapshot, err
	}
	get, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: state.target, NoRedirect: true})
	if err != nil {
		return snapshot, err
	}
	strictNoteStatus(t, "19c.12 "+expectation.label+" controlled GET", get)
	if get.Status != http.StatusOK {
		return snapshot, fmt.Errorf("controlled GET returned HTTP %d, want 200", get.Status)
	}
	snapshot.controlledBody = string(get.Body)
	if snapshot.controlledCurrent != expectation.current || snapshot.controlledHistory != state.history || snapshot.controlledCheckedOut != expectation.checkedOut || !reflect.DeepEqual(snapshot.controlledPredecessors, expectation.controlledPredecessors) || snapshot.controlledBody != expectation.controlledBody || snapshot.controlledColor != expectation.controlledColor {
		return snapshot, fmt.Errorf("controlled baseline differs: current %s/%s history %s/%s checkedOut %v/%v predecessors %v/%v body %q/%q color %q/%q", snapshot.controlledCurrent, expectation.current, snapshot.controlledHistory, state.history, snapshot.controlledCheckedOut, expectation.checkedOut, snapshot.controlledPredecessors, expectation.controlledPredecessors, snapshot.controlledBody, expectation.controlledBody, snapshot.controlledColor, expectation.controlledColor)
	}
	return snapshot, nil
}

func strictVersionGraphReadHistory(ctx context.Context, t *harness.T, state *strictVersionGraphState, expectation *strictVersionGraphExpectation, snapshot *strictVersionGraphSnapshot) error {
	resource, err := strictVersionLifecycleRead(ctx, t, state.history, "19c.12 "+expectation.label+" history", "version-set", "root-version")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleHistoryType(resource); err != nil {
		return err
	}
	versions, err := strictVersionLifecycleHrefs(t.Client, resource, "version-set")
	if err != nil {
		return err
	}
	root, err := strictVersionLifecycleHref(t.Client, resource, "root-version")
	if err != nil {
		return err
	}
	expectedVersions := append([]string(nil), expectation.versions...)
	sort.Strings(expectedVersions)
	snapshot.historyVersions = versions
	snapshot.historyRoot = root
	snapshot.historyType, err = strictVersionLifecycleResourceType(resource)
	if err != nil {
		return err
	}
	color, status, err := strictVersionLifecycleRequireProperty(resource.target, testNamespace, "color", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return err
	}
	if status == http.StatusOK {
		if len(color.Children) != 0 {
			return fmt.Errorf("history dead color property contains child elements")
		}
		snapshot.historyColor = color.Text
	}
	if root != expectation.root || !reflect.DeepEqual(versions, expectedVersions) {
		return fmt.Errorf("history root/version-set = %s/%v, want %s/%v", root, versions, expectation.root, expectedVersions)
	}
	return nil
}

func strictVersionGraphReadVersion(ctx context.Context, t *harness.T, state *strictVersionGraphState, expectation *strictVersionGraphExpectation, path string) (strictVersionGraphVersionSnapshot, error) {
	snapshot := strictVersionGraphVersionSnapshot{}
	resource, err := strictVersionLifecycleRead(ctx, t, path, "19c.12 "+expectation.label+" version "+path, "version-name", "predecessor-set", "successor-set", "version-history")
	if err != nil {
		return snapshot, err
	}
	snapshot.name, err = strictVersionLifecycleName(resource)
	if err != nil {
		return snapshot, err
	}
	snapshot.history, err = strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return snapshot, err
	}
	snapshot.predecessors, err = strictVersionLifecycleHrefs(t.Client, resource, "predecessor-set")
	if err != nil {
		return snapshot, err
	}
	snapshot.successors, err = strictVersionLifecycleHrefs(t.Client, resource, "successor-set")
	if err != nil {
		return snapshot, err
	}
	snapshot.resourceType, err = strictVersionLifecycleResourceType(resource)
	if err != nil {
		return snapshot, err
	}
	snapshot.color, err = strictVersionLifecycleColor(resource)
	if err != nil {
		return snapshot, err
	}
	get, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return snapshot, err
	}
	strictNoteStatus(t, "19c.12 "+expectation.label+" version GET "+path, get)
	if get.Status != http.StatusOK {
		return snapshot, fmt.Errorf("version GET %s returned HTTP %d, want 200", path, get.Status)
	}
	snapshot.body = string(get.Body)
	expectedPredecessors := append([]string{}, expectation.predecessors[path]...)
	expectedSuccessors := append([]string{}, expectation.successors[path]...)
	sort.Strings(expectedPredecessors)
	sort.Strings(expectedSuccessors)
	if snapshot.history != state.history || !reflect.DeepEqual(snapshot.predecessors, expectedPredecessors) || !reflect.DeepEqual(snapshot.successors, expectedSuccessors) || snapshot.body != expectation.bodies[path] || snapshot.color != expectation.colors[path] {
		return snapshot, fmt.Errorf("version %s baseline differs: history %s/%s predecessors %v/%v successors %v/%v body %q/%q color %q/%q", path, snapshot.history, state.history, snapshot.predecessors, expectedPredecessors, snapshot.successors, expectedSuccessors, snapshot.body, expectation.bodies[path], snapshot.color, expectation.colors[path])
	}
	return snapshot, nil
}

func strictVersionGraphCapture(ctx context.Context, t *harness.T, state *strictVersionGraphState, expectation *strictVersionGraphExpectation) (*strictVersionGraphSnapshot, error) {
	snapshot, err := strictVersionGraphReadControlled(ctx, t, state, expectation)
	if err != nil {
		return nil, err
	}
	if err := strictVersionGraphReadHistory(ctx, t, state, expectation, &snapshot); err != nil {
		return nil, err
	}
	snapshot.versions = map[string]strictVersionGraphVersionSnapshot{}
	names := map[string]bool{}
	for _, path := range expectation.versions {
		version, err := strictVersionGraphReadVersion(ctx, t, state, expectation, path)
		if err != nil {
			return nil, err
		}
		if names[version.name] {
			return nil, fmt.Errorf("version-name %q was reused in one history", version.name)
		}
		names[version.name] = true
		snapshot.versions[path] = version
	}
	return &snapshot, nil
}

func strictVersionGraphVerifyUnchanged(ctx context.Context, t *harness.T, state *strictVersionGraphState, expectation *strictVersionGraphExpectation, before *strictVersionGraphSnapshot, label string) error {
	after, err := strictVersionGraphCapture(ctx, t, state, expectation)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("%s changed content, dead properties, report membership, or graph links", label)
	}
	return nil
}

func strictVersionGraphProtocolError(t *harness.T, state *strictVersionGraphState, err error) error {
	if err == nil {
		return nil
	}
	if strictACEvaluationIsSkip(err) && !state.started {
		return err
	}
	var transport *url.Error
	if errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if strictACEvaluationIsSkip(err) {
		err = fmt.Errorf("%v", err)
	}
	return strictVersionGraphFail(t, "19c.12 "+state.history+" graph", err)
}

func strictVersionGraphDiscoverHistory(ctx context.Context, t *harness.T, state *strictVersionGraphState) {
	if state.history != "" || !state.vcCreated {
		return
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.12 deferred history discovery", "version-history")
	if err != nil {
		return
	}
	history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err == nil && strictVersionLifecyclePrefixMatch(history, state.prefixes) {
		state.history = history
	}
}

func strictVersionGraphDiscoverVersions(ctx context.Context, t *harness.T, state *strictVersionGraphState) error {
	if state.history == "" {
		return nil
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.history, "19c.12 cleanup version discovery", "version-set")
	if err != nil {
		return err
	}
	versions, err := strictVersionLifecycleHrefs(t.Client, resource, "version-set")
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, path := range state.versions {
		seen[path] = true
	}
	for _, path := range versions {
		if !seen[path] {
			state.versions = append(state.versions, path)
			seen[path] = true
		}
	}
	return nil
}

func strictVersionGraphCleanup(ctx context.Context, t *harness.T, state *strictVersionGraphState, label string) error {
	state.cleanupAttempted = true
	strictVersionGraphDiscoverHistory(ctx, t, state)
	var first error
	if err := strictVersionGraphDiscoverVersions(ctx, t, state); err != nil {
		first = err
	}
	for index := len(state.paths) - 1; index >= 0; index-- {
		path := state.paths[index]
		if err := strictSharingDeleteVerified(ctx, t.Client, path, label+" "+path); err != nil && first == nil {
			first = err
		}
	}
	if state.history != "" {
		if err := strictSharingDeleteVerified(ctx, t.Client, state.history, label+" history"); err != nil {
			if first == nil {
				first = err
			}
		} else {
			for _, path := range state.versions {
				if err := strictVersionLifecycleCleanupGET(ctx, t, path, label+" deleted version"); err != nil && first == nil {
					first = err
				}
			}
		}
	}
	members, err := strictACEvaluationMembers(ctx, t, state.home, label+" final home")
	if err != nil {
		if first == nil {
			first = err
		}
	} else if !reflect.DeepEqual(members, state.homeBaseline) && first == nil {
		first = fmt.Errorf("%s: original home membership differs after cleanup", label)
	}
	if first != nil {
		return first
	}
	state.cleaned = true
	return nil
}

func strictVersionGraphVerifySentinel(ctx context.Context, t *harness.T, state *strictVersionGraphState) error {
	if err := strictACEvaluationExpectGET(ctx, t, state.sentinel, state.sentinelBody, true, "19c.12 final sentinel GET"); err != nil {
		return err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.sentinel, "19c.12 final sentinel properties")
	if err != nil {
		return err
	}
	resourceType, err := strictVersionLifecycleResourceType(resource)
	if err != nil {
		return err
	}
	color, err := strictVersionLifecycleColor(resource)
	if err != nil {
		return err
	}
	if resourceType != state.sentinelType || color != "green" {
		return fmt.Errorf("unrelated sentinel changed: type %q/%q color %q/green", resourceType, state.sentinelType, color)
	}
	return nil
}

func strictVersionGraphRunCase(ctx context.Context, t *harness.T) (result error) {
	state, err := strictVersionGraphNewState(ctx, t)
	if err != nil {
		if strictACEvaluationIsSkip(err) {
			return harness.NotApplicablef("19c.12 %v", err)
		}
		return err
	}
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.12 %v", result)
		}
	}()
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictVersionGraphCleanup(cleanupCtx, t, state, "19c.12 deferred cleanup"); err != nil {
			t.Errorf("19c.12 deferred cleanup: %v", err)
		}
	}()
	state.root = strictVersionGraphChild(state.home, t.Fixtures.Path("version-graph"))
	if err := strictVersionGraphAddCollection(ctx, t, state, state.root); err != nil {
		return err
	}
	state.target = strictVersionGraphChild(state.root, "v.txt")
	if err := strictVersionGraphAddFile(ctx, t, state, state.target, []byte(state.targetBody)); err != nil {
		return err
	}
	state.sentinel = strictVersionGraphChild(state.root, "sentinel.txt")
	if err := strictVersionGraphAddFile(ctx, t, state, state.sentinel, state.sentinelBody); err != nil {
		return err
	}
	if !strictSetDeadProperty(ctx, t, state.target, "color", state.targetColor) || !strictSetDeadProperty(ctx, t, state.sentinel, "color", "green") {
		return fmt.Errorf("19c.12 dead-property fixture setup failed")
	}
	sentinel, err := strictVersionLifecycleRead(ctx, t, state.sentinel, "19c.12 unrelated sentinel baseline")
	if err != nil {
		return err
	}
	state.sentinelType, err = strictVersionLifecycleResourceType(sentinel)
	if err != nil {
		return err
	}
	if err := strictVersionGraphPreflight(ctx, t, state); err != nil {
		return strictVersionGraphProtocolError(t, state, err)
	}
	if err := strictVersionGraphInitialHistory(ctx, t, state); err != nil {
		return strictVersionGraphProtocolError(t, state, err)
	}
	if err := strictVersionGraphRunTopology(ctx, t, state, false); err != nil {
		return strictVersionGraphProtocolError(t, state, err)
	}
	branched, err := strictVersionGraphBranch(ctx, t, state)
	if err != nil {
		return strictVersionGraphProtocolError(t, state, err)
	}
	if branched {
		if err := strictVersionGraphRunTopology(ctx, t, state, true); err != nil {
			return strictVersionGraphProtocolError(t, state, err)
		}
	}
	if err := strictVersionGraphVerifySentinel(ctx, t, state); err != nil {
		return strictVersionGraphProtocolError(t, state, err)
	}
	if err := strictVersionGraphCleanup(ctx, t, state, "19c.12 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.12 completed %d applicable version-tree/expand-property profiles; generated fixtures, histories, and versions were cleaned", state.completed)
	return nil
}
