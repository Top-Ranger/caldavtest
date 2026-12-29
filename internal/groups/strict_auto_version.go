package groups

import (
	"bytes"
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
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictAutoVersionCaseID = "19c.14-auto-version-matrix"

type strictAutoVersionTrackedLock struct {
	path   string
	token  string
	active bool
}

type strictAutoVersionState struct {
	home             string
	homeBaseline     map[string]string
	paths            []string
	roots            []string
	historyOrder     []string
	histories        map[string]bool
	versions         map[string]bool
	known            map[string]bool
	locks            []strictAutoVersionTrackedLock
	sentinels        map[string]string
	completed        int
	cleaned          bool
	cleanupAttempted bool
}

type strictAutoVersionFixture struct {
	state *strictAutoVersionState
	name  string
	root  string
}

type strictAutoVersionVC struct {
	target     string
	history    string
	old        string
	targetType string
	oldVersion strictAutoVersionVersionSnapshot
	prefixes   []string
	collection bool
}

type strictAutoVersionProfile struct {
	name string
	run  func(context.Context, *harness.T, *strictAutoVersionState) error
}

func strictAutoVersionFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictAutoVersionChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictAutoVersionNewState(ctx context.Context, t *harness.T) (*strictAutoVersionState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.14 original home membership")
	if err != nil {
		return nil, err
	}
	return &strictAutoVersionState{
		home: home, homeBaseline: baseline, histories: map[string]bool{}, versions: map[string]bool{},
		known: map[string]bool{}, sentinels: map[string]string{},
	}, nil
}

func (s *strictAutoVersionState) addPath(path string) {
	if s.known[path] {
		return
	}
	s.known[path] = true
	s.paths = append(s.paths, path)
}

func (s *strictAutoVersionState) addRoot(path string) {
	s.addPath(path)
	s.roots = append(s.roots, path)
}

func (s *strictAutoVersionState) addHistory(path string) {
	if path == "" || s.histories[path] {
		return
	}
	s.histories[path] = true
	s.historyOrder = append(s.historyOrder, path)
}

func (s *strictAutoVersionState) addVersion(path string) {
	if path != "" {
		s.versions[path] = true
	}
}

func (s *strictAutoVersionState) trackLock(path, token string) {
	for index := range s.locks {
		if s.locks[index].path == path && s.locks[index].token == token {
			s.locks[index].active = true
			return
		}
	}
	s.locks = append(s.locks, strictAutoVersionTrackedLock{path: path, token: token, active: true})
}

func (s *strictAutoVersionState) observeLocks(path string, tokens []string) {
	present := map[string]bool{}
	for _, token := range tokens {
		present[token] = true
	}
	for index := range s.locks {
		if s.locks[index].path == path && !present[s.locks[index].token] {
			s.locks[index].active = false
		}
	}
}

func strictAutoVersionAddCollection(ctx context.Context, t *harness.T, state *strictAutoVersionState, path string) error {
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	state.addPath(path)
	return nil
}

func strictAutoVersionAddFile(ctx context.Context, t *harness.T, state *strictAutoVersionState, path string, body []byte) error {
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	state.addPath(path)
	return nil
}

func strictAutoVersionTrackDestination(t *harness.T, state *strictAutoVersionState, path string) {
	if state.known[path] {
		return
	}
	t.Fixtures.Track(strings.TrimPrefix(path, "/"))
	state.addPath(path)
}

func strictAutoVersionNewFixture(ctx context.Context, t *harness.T, state *strictAutoVersionState, name string) (*strictAutoVersionFixture, error) {
	fixture := &strictAutoVersionFixture{state: state, name: name, root: strictAutoVersionChild(state.home, t.Fixtures.Path("auto-version-"+name))}
	if err := strictAutoVersionAddCollection(ctx, t, state, fixture.root); err != nil {
		return nil, err
	}
	state.addRoot(fixture.root)
	sentinel := strictAutoVersionChild(fixture.root, "sentinel.txt")
	body := "sentinel-" + name
	if err := strictAutoVersionAddFile(ctx, t, state, sentinel, []byte(body)); err != nil {
		return nil, err
	}
	if !strictSetDeadProperty(ctx, t, sentinel, "color", "green") {
		return nil, fmt.Errorf("19c.14 %s sentinel color setup failed", name)
	}
	state.sentinels[sentinel] = body
	if err := strictACEvaluationExpectGET(ctx, t, sentinel, []byte(body), true, "19c.14 "+name+" sentinel baseline"); err != nil {
		return nil, err
	}
	return fixture, nil
}

func (f *strictAutoVersionFixture) addFile(ctx context.Context, t *harness.T, name, body, color string) (string, error) {
	path := strictAutoVersionChild(f.root, name)
	if err := strictAutoVersionAddFile(ctx, t, f.state, path, []byte(body)); err != nil {
		return "", err
	}
	if !strictSetDeadProperty(ctx, t, path, "color", color) {
		return "", fmt.Errorf("19c.14 %s color setup failed for %s", f.name, path)
	}
	if err := strictACEvaluationExpectGET(ctx, t, path, []byte(body), true, "19c.14 "+f.name+" file baseline"); err != nil {
		return "", err
	}
	return path, nil
}

func (f *strictAutoVersionFixture) addCollection(ctx context.Context, t *harness.T, name string) (string, error) {
	path := strictAutoVersionChild(f.root, name)
	if err := strictAutoVersionAddCollection(ctx, t, f.state, path); err != nil {
		return "", err
	}
	if !strictSetDeadProperty(ctx, t, path, "color", "blue") {
		return "", fmt.Errorf("19c.14 %s collection color setup failed for %s", f.name, path)
	}
	return path, nil
}

func strictAutoVersionPreflight(ctx context.Context, t *harness.T, path, label string, collection bool) ([]string, error) {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:options xmlns:D="DAV:"><D:version-history-collection-set/></D:options>`)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", strings.TrimPrefix(path, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" OPTIONS", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return nil, strictACEvaluationSkipf("%s OPTIONS returned HTTP %d", label, response.Status)
	}
	if response.Status != http.StatusOK {
		return nil, fmt.Errorf("%s OPTIONS returned HTTP %d, want 200", label, response.Status)
	}
	required := []string{"version-control", "version-history"}
	if collection {
		required = append(required, "version-controlled-collection")
	}
	tokens := davTokens(response.Headers)
	for _, token := range required {
		if !hasToken(tokens, token) {
			return nil, strictACEvaluationSkipf("%s OPTIONS omits DAV:%s", label, token)
		}
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("%s malformed OPTIONS response: %v", label, err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "options-response" {
		return nil, fmt.Errorf("%s OPTIONS response root is not DAV:options-response", label)
	}
	sets := strictXMLChildren(root, davNamespace, "version-history-collection-set")
	if len(sets) != 1 {
		return nil, fmt.Errorf("%s version-history-collection-set count = %d, want one", label, len(sets))
	}
	base, err := strictVersionLifecycleOptionsBase(t, response, path)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var prefixes []string
	for _, child := range sets[0].Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || len(child.Children) != 0 || strings.TrimSpace(child.Text) == "" {
			return nil, fmt.Errorf("%s invalid version-history-collection-set href", label)
		}
		resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, child.Text)
		if err != nil {
			return nil, err
		}
		if !sameOrigin {
			continue
		}
		prefix := strictPrincipalMatchPath(resolved.EscapedPath())
		if !seen[prefix] {
			seen[prefix] = true
			prefixes = append(prefixes, prefix)
		}
	}
	if len(prefixes) == 0 {
		return nil, strictACEvaluationSkipf("%s advertised no same-origin history collection", label)
	}
	return prefixes, nil
}

func (f *strictAutoVersionFixture) makeVC(ctx context.Context, t *harness.T, path string, collection bool) (*strictAutoVersionVC, error) {
	label := "19c.14 " + f.name
	prefixes, err := strictAutoVersionPreflight(ctx, t, path, label, collection)
	if err != nil {
		return nil, err
	}
	preVC, err := strictVersionLifecycleRead(ctx, t, path, label+" pre-VC baseline", "checked-in", "checked-out", "version-history")
	if err != nil {
		return nil, err
	}
	for _, property := range []string{"checked-in", "checked-out", "version-history"} {
		_, status, err := strictVersionLifecycleRequireProperty(preVC.target, davNamespace, property, http.StatusOK, http.StatusNotFound)
		if err != nil {
			return nil, err
		}
		if status == http.StatusOK {
			return nil, strictACEvaluationSkipf("%s generated target already exposes DAV:%s", label, property)
		}
	}
	preColor, err := strictVersionLifecycleColor(preVC)
	if err != nil {
		return nil, err
	}
	preType, err := strictVersionLifecycleResourceType(preVC)
	if err != nil {
		return nil, err
	}
	preBody := ""
	if !collection {
		get, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
		if err != nil {
			return nil, err
		}
		strictNoteStatus(t, label+" pre-VC GET", get)
		if get.Status != http.StatusOK {
			return nil, fmt.Errorf("%s pre-VC GET returned HTTP %d, want 200", label, get.Status)
		}
		preBody = string(get.Body)
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "VERSION-CONTROL", strings.TrimPrefix(path, "/"), nil, nil)
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" VERSION-CONTROL", response)
	if response.Status != http.StatusOK && response.Status != http.StatusCreated {
		return nil, fmt.Errorf("%s VERSION-CONTROL returned HTTP %d, want 200/201", label, response.Status)
	}
	if err := strictVersionLifecycleResponseBody(response, "version-control-response"); err != nil {
		return nil, err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, path, label+" VC baseline", "checked-in", "checked-out", "version-history", "auto-version")
	if err != nil {
		return nil, err
	}
	oldPath, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
	if err != nil {
		return nil, err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
		return nil, err
	}
	historyPath, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return nil, err
	}
	if oldPath == path || historyPath == path || oldPath == historyPath {
		return nil, fmt.Errorf("%s initial version and history URLs must be distinct", label)
	}
	if !strictVersionLifecyclePrefixMatch(oldPath, prefixes) || !strictVersionLifecyclePrefixMatch(historyPath, prefixes) {
		return nil, strictACEvaluationSkipf("%s initial version or history is outside the preflighted collections", label)
	}
	f.state.addHistory(historyPath)
	f.state.addVersion(oldPath)
	baseline, err := strictAutoVersionCapture(ctx, t, f.state, path, historyPath, collection, label+" initial snapshot")
	if err != nil {
		return nil, err
	}
	oldVersion, ok := baseline.versions[oldPath]
	if !ok {
		return nil, fmt.Errorf("%s initial history omitted %s", label, oldPath)
	}
	if baseline.resource.body != preBody || baseline.resource.color != preColor || oldVersion.body != preBody || oldVersion.color != preColor || oldVersion.resourceType != preType {
		return nil, fmt.Errorf("%s initial version did not preserve pre-VC content, dead color, or resourcetype: resource %q/%q version %q/%q/%q, want %q/%q/%q", label, baseline.resource.body, baseline.resource.color, oldVersion.body, oldVersion.color, oldVersion.resourceType, preBody, preColor, preType)
	}
	vc := &strictAutoVersionVC{target: path, history: historyPath, old: oldPath, targetType: baseline.resource.resourceType, oldVersion: oldVersion, prefixes: prefixes, collection: collection}
	expected := strictAutoVersionLinearExpectation(vc, strictAutoVersionExpectOptions{
		newPath: oldPath, body: baseline.resource.body, color: baseline.resource.color,
		autoVersion: baseline.resource.autoVersion, mode: strictAutoVersionExistingCheckedIn,
		lockTokens: baseline.resource.lockTokens,
	})
	if err := strictAutoVersionCompare(baseline, expected); err != nil {
		return nil, fmt.Errorf("%s initial snapshot: %w", label, err)
	}
	return vc, nil
}

func (f *strictAutoVersionFixture) setAuto(ctx context.Context, t *harness.T, vc *strictAutoVersionVC, value string) error {
	label := "19c.14 " + f.name + " auto-version=" + value
	before, err := strictAutoVersionCapture(ctx, t, f.state, vc.target, vc.history, vc.collection, label+" before")
	if err != nil {
		return err
	}
	key := strictWrongStatePropertyKey{space: davNamespace, local: "auto-version"}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", strings.TrimPrefix(vc.target, "/"), strictWrongStateAutoProperty(value), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" setup", response)
	refused, err := strictWrongStatePatchRefusal(response, vc.target, key, t.Client)
	if err != nil {
		return err
	}
	if refused {
		after, err := strictAutoVersionCapture(ctx, t, f.state, vc.target, vc.history, vc.collection, label+" refused readback")
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(before, after) {
			return fmt.Errorf("%s refusal changed resource, history, version, lock, or membership state", label)
		}
		return strictACEvaluationSkipf("%s was refused with HTTP %d and left state unchanged", label, response.Status)
	}
	if err := strictWrongStatePatchSuccess(response, vc.target, key, t.Client); err != nil {
		return err
	}
	expected := strictAutoVersionLinearExpectation(vc, strictAutoVersionExpectOptions{
		newPath: vc.old, body: before.resource.body, color: before.resource.color,
		autoVersion: value, mode: strictAutoVersionExistingCheckedIn, lockTokens: before.resource.lockTokens,
	})
	return strictAutoVersionExpectSnapshot(ctx, t, f.state, vc, expected, label+" readback")
}

func strictAutoVersionNewFileVC(ctx context.Context, t *harness.T, state *strictAutoVersionState, name, value string) (*strictAutoVersionFixture, *strictAutoVersionVC, error) {
	fixture, err := strictAutoVersionNewFixture(ctx, t, state, name)
	if err != nil {
		return nil, nil, err
	}
	target, err := fixture.addFile(ctx, t, "target.txt", "v1", "blue")
	if err != nil {
		return nil, nil, err
	}
	vc, err := fixture.makeVC(ctx, t, target, false)
	if err != nil {
		return nil, nil, err
	}
	if err := fixture.setAuto(ctx, t, vc, value); err != nil {
		return nil, nil, err
	}
	return fixture, vc, nil
}

func strictAutoVersionDiscoverHistories(ctx context.Context, t *harness.T, state *strictAutoVersionState) {
	for _, path := range state.paths {
		resource, err := strictVersionLifecycleRead(ctx, t, path, "19c.14 cleanup history discovery", "version-history")
		if err != nil {
			continue
		}
		history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
		if err == nil {
			state.addHistory(history)
		}
	}
	for _, history := range state.historyOrder {
		resource, err := strictVersionLifecycleRead(ctx, t, history, "19c.14 cleanup version discovery", "version-set")
		if err != nil {
			continue
		}
		versions, err := strictVersionLifecycleHrefs(t.Client, resource, "version-set")
		if err == nil {
			for _, version := range versions {
				state.addVersion(version)
			}
		}
	}
}

func strictAutoVersionCleanupLocks(ctx context.Context, t *harness.T, state *strictAutoVersionState, label string) error {
	var first error
	for index := len(state.locks) - 1; index >= 0; index-- {
		lock := state.locks[index]
		if !lock.active {
			continue
		}
		response, err := t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", strings.TrimPrefix(lock.path, "/"), nil, map[string]string{"Lock-Token": "<" + lock.token + ">"})
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		strictNoteStatus(t, label+" cleanup UNLOCK", response)
		if response.Status >= 400 && response.Status != http.StatusNotFound && response.Status != http.StatusConflict && first == nil {
			first = fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", lock.path, response.Status)
		}
		resource, err := strictVersionLifecycleRead(ctx, t, lock.path, label+" cleanup lock readback", "lockdiscovery")
		if err == nil {
			node, _, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "lockdiscovery", http.StatusOK, http.StatusNotFound)
			if err == nil {
				tokens := strictAutoVersionLockTokens(node)
				for _, token := range tokens {
					if token == lock.token && first == nil {
						first = fmt.Errorf("cleanup lock %s remains on %s", lock.token, lock.path)
					}
				}
				state.observeLocks(lock.path, tokens)
			}
		}
	}
	return first
}

func strictAutoVersionVerifySentinels(ctx context.Context, t *harness.T, state *strictAutoVersionState, label string) error {
	paths := make([]string, 0, len(state.sentinels))
	for path := range state.sentinels {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" sentinel "+path, response)
		if response.Status != http.StatusOK {
			return fmt.Errorf("%s sentinel GET returned HTTP %d, want 200", path, response.Status)
		}
		if !bytes.Equal(response.Body, []byte(state.sentinels[path])) {
			return fmt.Errorf("%s sentinel body = %q, want %q", path, response.Body, state.sentinels[path])
		}
		resource, err := strictVersionLifecycleRead(ctx, t, path, label+" sentinel properties "+path)
		if err != nil {
			return err
		}
		color, err := strictVersionLifecycleColor(resource)
		if err != nil {
			return err
		}
		if color != "green" {
			return fmt.Errorf("unrelated sentinel %s color = %q, want green", path, color)
		}
	}
	return nil
}

func strictAutoVersionCleanup(ctx context.Context, t *harness.T, state *strictAutoVersionState, label string) error {
	state.cleanupAttempted = true
	var first error
	if err := strictAutoVersionVerifySentinels(ctx, t, state, label); err != nil {
		first = err
	}
	if err := strictAutoVersionCleanupLocks(ctx, t, state, label); err != nil && first == nil {
		first = err
	}
	strictAutoVersionDiscoverHistories(ctx, t, state)
	for index := len(state.roots) - 1; index >= 0; index-- {
		if err := strictSharingDeleteVerified(ctx, t.Client, state.roots[index], label+" root "+state.roots[index]); err != nil && first == nil {
			first = err
		}
	}
	for index := len(state.paths) - 1; index >= 0; index-- {
		if err := strictSharingDeleteVerified(ctx, t.Client, state.paths[index], label+" "+state.paths[index]); err != nil && first == nil {
			first = err
		}
	}
	for index := len(state.historyOrder) - 1; index >= 0; index-- {
		history := state.historyOrder[index]
		if err := strictSharingDeleteVerified(ctx, t.Client, history, label+" history "+history); err != nil && first == nil {
			first = err
		}
	}
	versions := make([]string, 0, len(state.versions))
	for version := range state.versions {
		versions = append(versions, version)
	}
	sort.Strings(versions)
	for _, version := range versions {
		if err := strictVersionLifecycleCleanupGET(ctx, t, version, label+" deleted version "+version); err != nil && first == nil {
			first = err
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

func strictAutoVersionProfileError(t *harness.T, label string, err error) error {
	var transport *url.Error
	if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) || errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return strictAutoVersionFail(t, label, err)
}

func strictAutoVersionRunProfile(ctx context.Context, t *harness.T, state *strictAutoVersionState, profile strictAutoVersionProfile) (bool, error) {
	if err := profile.run(ctx, t, state); err != nil {
		if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) {
			t.Notef("19c.14 reduced coverage: %s: %v", profile.name, err)
			return false, nil
		}
		return false, strictAutoVersionProfileError(t, "19c.14 "+profile.name, err)
	}
	t.Notef("19c.14 completed %s", profile.name)
	return true, nil
}

func strictAutoVersionRunCase(ctx context.Context, t *harness.T) error {
	return strictAutoVersionRunProfiles(ctx, t, strictAutoVersionProfiles)
}

func strictAutoVersionRunProfiles(ctx context.Context, t *harness.T, profiles []strictAutoVersionProfile) (result error) {
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.14 %v", result)
		}
	}()
	state, err := strictAutoVersionNewState(ctx, t)
	if err != nil {
		return err
	}
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictAutoVersionCleanup(cleanupCtx, t, state, "19c.14 deferred cleanup"); err != nil {
			t.Errorf("19c.14 deferred cleanup: %v", err)
		}
	}()
	for _, profile := range profiles {
		completed, err := strictAutoVersionRunProfile(ctx, t, state, profile)
		if err != nil {
			return err
		}
		if completed {
			state.completed++
		}
	}
	if state.completed == 0 {
		return strictACEvaluationSkipf("no auto-version profile was applicable")
	}
	if err := strictAutoVersionCleanup(ctx, t, state, "19c.14 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.14 completed %d applicable auto-version profiles; generated locks, fixtures, histories, and versions were cleaned", state.completed)
	return nil
}

func strictAutoVersionDestination(t *harness.T, path string) (string, error) {
	base, err := strictVersionLifecycleResourceBase(t.Client, path)
	if err != nil {
		return "", err
	}
	if base.Scheme != "http" && base.Scheme != "https" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", fmt.Errorf("unsafe Destination URL %s", base.String())
	}
	return base.String(), nil
}

func strictAutoVersionRequest(ctx context.Context, t *harness.T, method, path string, body []byte, headers map[string]string, label string) (*client.Response, error) {
	response, err := t.Client.Do(ctx, client.Request{Method: method, Path: path, Body: body, Headers: headers, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}
