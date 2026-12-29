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
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictWorkingCaseID = "19c.13-working-resource-lifecycle"

type strictWorkingState struct {
	home                string
	homeBaseline        map[string]string
	root                string
	target              string
	sentinel            string
	sentinelBody        []byte
	sentinelType        string
	paths               []string
	prefixes            []string
	history             string
	versions            []string
	workingOrder        []string
	working             map[string]*strictWorkingResource
	predecessors        map[string][]string
	successors          map[string][]string
	checkouts           map[string][]string
	bodies              map[string]string
	colors              map[string]string
	versionTypes        map[string]string
	versionNames        map[string]string
	versionCheckoutFork map[string]string
	versionCheckinFork  map[string]string
	targetCurrent       string
	targetBody          string
	targetColor         string
	controlledType      string
	controlledInit      bool
	historyColor        string
	historyColorPresent bool
	historyInit         bool
	vcCreated           bool
	completed           int
	cleaned             bool
	cleanupAttempted    bool
}

type strictWorkingResource struct {
	path         string
	source       string
	autoUpdate   string
	body         string
	color        string
	resourceType string
	predecessors []string
	checkoutFork string
	checkinFork  string
	initialized  bool
	deleted      bool
}

type strictWorkingResourceSnapshot struct {
	source            string
	autoUpdate        string
	autoUpdatePresent bool
	body              string
	color             string
	resourceType      string
	predecessors      []string
	checkoutFork      string
	checkinFork       string
}

type strictWorkingVersionSnapshot struct {
	name         string
	history      string
	body         string
	color        string
	resourceType string
	predecessors []string
	successors   []string
	checkouts    []string
	checkoutFork string
	checkinFork  string
}

type strictWorkingControlledSnapshot struct {
	current      string
	history      string
	body         string
	color        string
	resourceType string
}

type strictWorkingHistorySnapshot struct {
	root         string
	resourceType string
	color        string
	colorPresent bool
	versions     []string
}

type strictWorkingSystemSnapshot struct {
	controlled strictWorkingControlledSnapshot
	history    strictWorkingHistorySnapshot
	versions   map[string]strictWorkingVersionSnapshot
	working    map[string]strictWorkingResourceSnapshot
}

type strictWorkingHTTPError struct {
	label  string
	status int
}

func (e *strictWorkingHTTPError) Error() string {
	return fmt.Sprintf("%s returned HTTP %d", e.label, e.status)
}

type strictWorkingReducedError struct {
	reason string
}

func (e *strictWorkingReducedError) Error() string { return e.reason }

func strictWorkingReducedf(format string, args ...any) error {
	return &strictWorkingReducedError{reason: fmt.Sprintf(format, args...)}
}

func strictWorkingFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictWorkingChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictWorkingNewState(ctx context.Context, t *harness.T) (*strictWorkingState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.13 original home membership")
	if err != nil {
		return nil, err
	}
	return &strictWorkingState{
		home: home, homeBaseline: baseline, sentinelBody: []byte("working-resource-original-sentinel"), targetBody: "v1", targetColor: "blue",
		working: map[string]*strictWorkingResource{}, predecessors: map[string][]string{}, successors: map[string][]string{}, checkouts: map[string][]string{},
		bodies: map[string]string{}, colors: map[string]string{}, versionTypes: map[string]string{}, versionNames: map[string]string{},
		versionCheckoutFork: map[string]string{}, versionCheckinFork: map[string]string{},
	}, nil
}

func strictWorkingAddCollection(ctx context.Context, t *harness.T, state *strictWorkingState, path string) error {
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictWorkingAddFile(ctx context.Context, t *harness.T, state *strictWorkingState, path string, body []byte) error {
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictWorkingPreflight(ctx context.Context, t *harness.T, state *strictWorkingState) error {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:options xmlns:D="DAV:"><D:version-history-collection-set/></D:options>`)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", strings.TrimPrefix(state.target, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.13 working-resource OPTIONS preflight", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictACEvaluationSkipf("working-resource OPTIONS returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK {
		return strictWorkingFail(t, "19c.13 working-resource OPTIONS", fmt.Errorf("returned HTTP %d, want 200", response.Status))
	}
	tokens := davTokens(response.Headers)
	for _, token := range []string{"version-control", "working-resource", "version-history"} {
		if !hasToken(tokens, token) {
			return strictACEvaluationSkipf("target OPTIONS omits DAV:%s", token)
		}
	}
	if hasToken(tokens, "checkout-in-place") {
		t.Notef("19c.13 target also advertises checkout-in-place; working-resource profiles do not rely on it")
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictWorkingFail(t, "19c.13 working-resource OPTIONS", fmt.Errorf("malformed response XML: %v", err))
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "options-response" {
		return strictWorkingFail(t, "19c.13 working-resource OPTIONS", fmt.Errorf("response root is not DAV:options-response"))
	}
	sets := strictXMLChildren(root, davNamespace, "version-history-collection-set")
	if len(sets) != 1 {
		return strictWorkingFail(t, "19c.13 working-resource OPTIONS", fmt.Errorf("version-history-collection-set count = %d, want one", len(sets)))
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
			return strictWorkingFail(t, "19c.13 working-resource OPTIONS", fmt.Errorf("invalid version-history-collection-set href"))
		}
		resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, child.Text)
		if err != nil {
			return strictWorkingFail(t, "19c.13 working-resource OPTIONS", err)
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
	baseline, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.13 versionable baseline", "checked-in", "checked-out", "version-history")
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
		return strictWorkingFail(t, "19c.13 versionable baseline", fmt.Errorf("color = %q, want %q", color, state.targetColor))
	}
	return strictACEvaluationExpectGET(ctx, t, state.target, []byte(state.targetBody), true, "19c.13 versionable baseline GET")
}

func strictWorkingMethod(ctx context.Context, t *harness.T, path, method, label, responseLocal string, body []byte) (*client.Response, error) {
	headers := map[string]string{}
	if len(body) != 0 {
		headers["Content-Type"] = "application/xml; charset=utf-8"
	}
	response, err := t.Client.Do(ctx, client.Request{Method: method, Path: path, Body: body, Headers: headers, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	if response.Status < 200 || response.Status >= 300 {
		return response, &strictWorkingHTTPError{label: label, status: response.Status}
	}
	if responseLocal != "" {
		if err := strictVersionLifecycleResponseBody(response, responseLocal); err != nil {
			return response, strictWorkingFail(t, label, err)
		}
	}
	if method == "CHECKOUT" || method == "CHECKIN" {
		strictExpectNoCache(t, label, response)
	}
	return response, nil
}

func strictWorkingLocation(t *harness.T, state *strictWorkingState, response *client.Response, requestPath string, version bool) (string, error) {
	location := strings.TrimSpace(response.Headers.Get("Location"))
	parsed, err := url.Parse(location)
	if location == "" || err != nil || !parsed.IsAbs() || parsed.Host == "" || parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", strictWorkingFail(t, "19c.13 "+requestPath+" Location", fmt.Errorf("Location = %q, want an absolute HTTP(S) URL", location))
	}
	base := response.URL
	if base == nil {
		base, err = strictVersionLifecycleResourceBase(t.Client, requestPath)
		if err != nil {
			return "", err
		}
	}
	resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, location)
	if err != nil {
		return "", strictWorkingFail(t, "19c.13 "+requestPath+" Location", err)
	}
	if !sameOrigin {
		return "", strictWorkingReducedf("cross-origin Location %q was not dereferenced", location)
	}
	path := strictPrincipalMatchPath(resolved.EscapedPath())
	known := map[string]bool{state.target: true, state.history: true, state.root: true, state.sentinel: true}
	for _, existing := range state.versions {
		known[existing] = true
	}
	for _, existing := range state.workingOrder {
		known[existing] = true
	}
	if known[path] {
		return "", strictWorkingFail(t, "19c.13 "+requestPath+" Location", fmt.Errorf("Location %s reused a known lifecycle URL", path))
	}
	if version && !strictVersionLifecyclePrefixMatch(path, state.prefixes) {
		return "", strictWorkingReducedf("new version URL %s is outside the preflighted same-origin collections", path)
	}
	return path, nil
}

func strictWorkingInitialVersion(ctx context.Context, t *harness.T, state *strictWorkingState) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "VERSION-CONTROL", strings.TrimPrefix(state.target, "/"), nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.13 initial VERSION-CONTROL", response)
	if response.Status != http.StatusOK && response.Status != http.StatusCreated {
		return strictWorkingFail(t, "19c.13 initial VERSION-CONTROL", fmt.Errorf("returned HTTP %d, want 200/201", response.Status))
	}
	if err := strictVersionLifecycleResponseBody(response, "version-control-response"); err != nil {
		return strictWorkingFail(t, "19c.13 initial VERSION-CONTROL", err)
	}
	state.vcCreated = true
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.13 initial checked-in resource", "checked-in", "checked-out", "version-history")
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
		return strictWorkingFail(t, "19c.13 initial VERSION-CONTROL", fmt.Errorf("initial version and history URLs must be distinct"))
	}
	if !strictVersionLifecyclePrefixMatch(oldPath, state.prefixes) || !strictVersionLifecyclePrefixMatch(history, state.prefixes) {
		return strictACEvaluationSkipf("initial version or history is outside the preflighted same-origin collections")
	}
	state.history = history
	state.versions = []string{oldPath}
	state.targetCurrent = oldPath
	state.predecessors[oldPath] = []string{}
	state.successors[oldPath] = []string{}
	state.checkouts[oldPath] = []string{}
	state.bodies[oldPath] = "v1"
	state.colors[oldPath] = "blue"
	return nil
}

func strictWorkingResetCheckouts(state *strictWorkingState) {
	state.checkouts = map[string][]string{}
	for _, path := range state.versions {
		state.checkouts[path] = []string{}
	}
	for _, path := range state.workingOrder {
		working := state.working[path]
		if !working.deleted {
			state.checkouts[working.source] = append(state.checkouts[working.source], path)
		}
	}
	for path := range state.checkouts {
		sort.Strings(state.checkouts[path])
	}
}

func strictWorkingAddWorking(state *strictWorkingState, path, source, autoUpdate string) {
	working := &strictWorkingResource{path: path, source: source, autoUpdate: autoUpdate, body: state.bodies[source], color: state.colors[source], predecessors: []string{source}}
	state.working[path] = working
	state.workingOrder = append(state.workingOrder, path)
	strictWorkingResetCheckouts(state)
}

func strictWorkingAddVersion(state *strictWorkingState, path string, working *strictWorkingResource) {
	state.versions = append(state.versions, path)
	state.predecessors[path] = append([]string(nil), working.predecessors...)
	state.successors[path] = []string{}
	state.checkouts[path] = []string{}
	state.bodies[path] = working.body
	state.colors[path] = working.color
	state.versionTypes[path] = working.resourceType
	state.versionCheckoutFork[path] = working.checkoutFork
	state.versionCheckinFork[path] = working.checkinFork
	for _, predecessor := range working.predecessors {
		state.successors[predecessor] = append(state.successors[predecessor], path)
		sort.Strings(state.successors[predecessor])
	}
	if working.autoUpdate != "" {
		state.targetCurrent = path
		state.targetBody = working.body
		state.targetColor = working.color
	}
}

func strictWorkingGET(ctx context.Context, t *harness.T, path, label string) (string, error) {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusOK {
		return "", fmt.Errorf("%s GET returned HTTP %d, want 200", label, response.Status)
	}
	return string(response.Body), nil
}

func strictWorkingExpectAbsent(ctx context.Context, t *harness.T, path, label string) error {
	get, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" GET", get)
	if get.Status != http.StatusNotFound {
		return fmt.Errorf("%s GET returned HTTP %d, want 404", label, get.Status)
	}
	propfind, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:resourcetype/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" PROPFIND", propfind)
	if propfind.Status != http.StatusNotFound {
		return fmt.Errorf("%s PROPFIND returned HTTP %d, want 404", label, propfind.Status)
	}
	return nil
}

func strictWorkingDiscoverHistory(ctx context.Context, t *harness.T, state *strictWorkingState) {
	if state.history != "" || !state.vcCreated {
		return
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.13 deferred history discovery", "version-history")
	if err != nil {
		return
	}
	history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err == nil && strictVersionLifecyclePrefixMatch(history, state.prefixes) {
		state.history = history
	}
}

func strictWorkingDiscoverVersions(ctx context.Context, t *harness.T, state *strictWorkingState) error {
	if state.history == "" {
		return nil
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.history, "19c.13 cleanup version discovery", "version-set")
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

func strictWorkingIdentity(ctx context.Context, t *harness.T, state *strictWorkingState, working *strictWorkingResource) (bool, error) {
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: working.path, Body: dav.PropfindBody(false, "<D:checked-out/>", "<D:auto-update/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusNotFound {
		return false, nil
	}
	if response.Status != http.StatusMultiStatus {
		return false, fmt.Errorf("cleanup identity %s returned HTTP %d", working.path, response.Status)
	}
	target, err := strictACEvaluationResponse(t, t.Client, response, working.path, "19c.13 cleanup working identity")
	if err != nil {
		return false, err
	}
	checkedOut, _, err := strictVersionLifecycleRequireProperty(target, davNamespace, "checked-out", http.StatusOK)
	if err != nil {
		return false, err
	}
	hrefs := strictXMLHrefs(checkedOut)
	if len(hrefs) != 1 {
		return false, fmt.Errorf("cleanup working %s checked-out href count = %d", working.path, len(hrefs))
	}
	source, err := strictVersionLifecyclePath(t.Client, working.path, hrefs[0])
	if err != nil || source != working.source {
		return false, fmt.Errorf("cleanup working %s source = %s, want %s", working.path, source, working.source)
	}
	node, status, err := strictVersionLifecycleRequireProperty(target, davNamespace, "auto-update", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return false, err
	}
	if working.autoUpdate == "" {
		if status != http.StatusNotFound {
			return false, fmt.Errorf("cleanup working %s unexpectedly has auto-update", working.path)
		}
		return true, nil
	}
	if status != http.StatusOK {
		return false, fmt.Errorf("cleanup working %s lost auto-update", working.path)
	}
	values := strictXMLHrefs(node)
	if len(values) != 1 {
		return false, fmt.Errorf("cleanup working %s auto-update href count = %d", working.path, len(values))
	}
	resolved, err := strictVersionLifecyclePath(t.Client, working.path, values[0])
	if err != nil || resolved != working.autoUpdate {
		return false, fmt.Errorf("cleanup working %s auto-update = %s, want %s", working.path, resolved, working.autoUpdate)
	}
	return true, nil
}

func strictWorkingCleanup(ctx context.Context, t *harness.T, state *strictWorkingState, label string) error {
	state.cleanupAttempted = true
	strictWorkingDiscoverHistory(ctx, t, state)
	var first error
	if err := strictWorkingDiscoverVersions(ctx, t, state); err != nil {
		first = err
	}
	for index := len(state.workingOrder) - 1; index >= 0; index-- {
		working := state.working[state.workingOrder[index]]
		if working.deleted {
			continue
		}
		present, err := strictWorkingIdentity(ctx, t, state, working)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if !present {
			working.deleted = true
			continue
		}
		if err := strictSharingDeleteVerified(ctx, t.Client, working.path, label+" working "+working.path); err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		working.deleted = true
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

func strictWorkingVerifySentinel(ctx context.Context, t *harness.T, state *strictWorkingState) error {
	if err := strictACEvaluationExpectGET(ctx, t, state.sentinel, state.sentinelBody, true, "19c.13 final sentinel GET"); err != nil {
		return err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.sentinel, "19c.13 final sentinel properties")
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

func strictWorkingFinish(ctx context.Context, t *harness.T, state *strictWorkingState, reduced string) error {
	if err := strictWorkingVerifySentinel(ctx, t, state); err != nil {
		return err
	}
	if err := strictWorkingCleanup(ctx, t, state, "19c.13 explicit cleanup"); err != nil {
		return err
	}
	if state.completed == 0 && reduced != "" {
		return strictACEvaluationSkipf("%s", reduced)
	}
	if reduced != "" {
		t.Notef("19c.13 reduced coverage: %s", reduced)
	}
	t.Notef("19c.13 completed %d applicable working-resource profiles; generated working resources, fixtures, histories, and versions were cleaned", state.completed)
	return nil
}

func strictWorkingOutcome(ctx context.Context, t *harness.T, state *strictWorkingState, err error) error {
	if err == nil {
		return strictWorkingFinish(ctx, t, state, "")
	}
	var reduced *strictWorkingReducedError
	if errors.As(err, &reduced) {
		return strictWorkingFinish(ctx, t, state, reduced.reason)
	}
	if strictACEvaluationIsSkip(err) {
		return strictWorkingFinish(ctx, t, state, err.Error())
	}
	var transport *url.Error
	if errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return strictWorkingFail(t, "19c.13 working-resource lifecycle", err)
}

func strictWorkingRunCase(ctx context.Context, t *harness.T) (result error) {
	state, err := strictWorkingNewState(ctx, t)
	if err != nil {
		if strictACEvaluationIsSkip(err) {
			return harness.NotApplicablef("19c.13 %v", err)
		}
		return err
	}
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.13 %v", result)
		}
	}()
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictWorkingCleanup(cleanupCtx, t, state, "19c.13 deferred cleanup"); err != nil {
			t.Errorf("19c.13 deferred cleanup: %v", err)
		}
	}()
	state.root = strictWorkingChild(state.home, t.Fixtures.Path("working-resource"))
	if err := strictWorkingAddCollection(ctx, t, state, state.root); err != nil {
		return err
	}
	state.target = strictWorkingChild(state.root, "v.txt")
	if err := strictWorkingAddFile(ctx, t, state, state.target, []byte(state.targetBody)); err != nil {
		return err
	}
	state.sentinel = strictWorkingChild(state.root, "sentinel.txt")
	if err := strictWorkingAddFile(ctx, t, state, state.sentinel, state.sentinelBody); err != nil {
		return err
	}
	if !strictSetDeadProperty(ctx, t, state.target, "color", state.targetColor) || !strictSetDeadProperty(ctx, t, state.sentinel, "color", "green") {
		return fmt.Errorf("19c.13 dead-property fixture setup failed")
	}
	sentinel, err := strictVersionLifecycleRead(ctx, t, state.sentinel, "19c.13 unrelated sentinel baseline")
	if err != nil {
		return err
	}
	state.sentinelType, err = strictVersionLifecycleResourceType(sentinel)
	if err != nil {
		return err
	}
	if err := strictWorkingPreflight(ctx, t, state); err != nil {
		return strictWorkingOutcome(ctx, t, state, err)
	}
	if err := strictWorkingInitialVersion(ctx, t, state); err != nil {
		return strictWorkingOutcome(ctx, t, state, err)
	}
	if err := strictWorkingRunProfiles(ctx, t, state); err != nil {
		return strictWorkingOutcome(ctx, t, state, err)
	}
	return strictWorkingOutcome(ctx, t, state, nil)
}
