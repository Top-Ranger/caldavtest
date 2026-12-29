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
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictWrongStateLock struct {
	path               string
	token              string
	predecessor        []string
	restorePredecessor bool
}

type strictVersionWrongStateState struct {
	label            string
	home             string
	homeBaseline     map[string]string
	paths            []string
	roots            []string
	known            map[string]bool
	historyOrder     []string
	histories        map[string]bool
	versions         map[string]bool
	locks            []strictWrongStateLock
	cleaned          bool
	cleanupAttempted bool
}

type strictVersionWrongStateFixture struct {
	state             *strictVersionWrongStateState
	label             string
	name              string
	root              string
	additional        []string
	prefixes          []string
	resources         []strictWrongStateResourceSpec
	historyByResource map[string]string
	currentByResource map[string]string
}

func strictWrongStateFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictWrongStateChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictWrongStateNewState(ctx context.Context, t *harness.T) (*strictVersionWrongStateState, error) {
	return strictWrongStateNewStateLabel(ctx, t, "19c.9")
}

func strictWrongStateNewStateLabel(ctx context.Context, t *harness.T, label string) (*strictVersionWrongStateState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, label+" original home membership")
	if err != nil {
		return nil, err
	}
	return &strictVersionWrongStateState{
		label: label, home: home, homeBaseline: baseline, known: map[string]bool{},
		histories: map[string]bool{}, versions: map[string]bool{},
	}, nil
}

func (s *strictVersionWrongStateState) addPath(path string) {
	if s.known[path] {
		return
	}
	s.known[path] = true
	s.paths = append(s.paths, path)
}

func (s *strictVersionWrongStateState) addHistory(path string) {
	if path == "" || s.histories[path] {
		return
	}
	s.histories[path] = true
	s.historyOrder = append(s.historyOrder, path)
}

func (s *strictVersionWrongStateState) addVersion(path string) {
	if path != "" {
		s.versions[path] = true
	}
}

func strictWrongStateAddCollection(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, path string) error {
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	state.addPath(path)
	return nil
}

func strictWrongStateAddFile(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, path string, body []byte) error {
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	state.addPath(path)
	return nil
}

func strictWrongStateTrackDestination(t *harness.T, state *strictVersionWrongStateState, path string) {
	if state.known[path] {
		return
	}
	t.Fixtures.Track(strings.TrimPrefix(path, "/"))
	state.addPath(path)
}

func strictWrongStateNewFixture(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, name string) (*strictVersionWrongStateFixture, error) {
	return strictWrongStateNewFixtureLabel(ctx, t, state, name, "19c.9", "wrong-state-")
}

func strictWrongStateNewFixtureLabel(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, name, label, prefix string, additional ...string) (*strictVersionWrongStateFixture, error) {
	fixture := &strictVersionWrongStateFixture{
		state: state, label: label, name: name, root: strictWrongStateChild(state.home, t.Fixtures.Path(prefix+name)), additional: additional,
		historyByResource: map[string]string{}, currentByResource: map[string]string{},
	}
	if err := strictWrongStateAddCollection(ctx, t, state, fixture.root); err != nil {
		return nil, err
	}
	state.roots = append(state.roots, fixture.root)
	fixture.addResource(strictWrongStateResourceSpec{path: fixture.root, members: true})
	sentinel := strictWrongStateChild(fixture.root, "sentinel.txt")
	if err := strictWrongStateAddFile(ctx, t, state, sentinel, []byte("sentinel-"+name)); err != nil {
		return nil, err
	}
	if !strictSetDeadProperty(ctx, t, sentinel, "color", "green") {
		return nil, fmt.Errorf("sentinel color setup failed")
	}
	fixture.addResource(strictWrongStateResourceSpec{path: sentinel, body: true})
	if err := strictACEvaluationExpectGET(ctx, t, sentinel, []byte("sentinel-"+name), true, label+" "+name+" sentinel baseline"); err != nil {
		return nil, err
	}
	return fixture, nil
}

func (f *strictVersionWrongStateFixture) addResource(spec strictWrongStateResourceSpec) {
	for index := range f.resources {
		if f.resources[index].path == spec.path {
			f.resources[index].body = f.resources[index].body || spec.body
			f.resources[index].members = f.resources[index].members || spec.members
			f.resources[index].extraProperties = append(f.resources[index].extraProperties, spec.extraProperties...)
			return
		}
	}
	f.resources = append(f.resources, spec)
}

func (f *strictVersionWrongStateFixture) addFile(ctx context.Context, t *harness.T, name, body, color string) (string, error) {
	path := strictWrongStateChild(f.root, name)
	if err := strictWrongStateAddFile(ctx, t, f.state, path, []byte(body)); err != nil {
		return "", err
	}
	if !strictSetDeadProperty(ctx, t, path, "color", color) {
		return "", fmt.Errorf("color setup failed for %s", path)
	}
	f.addResource(strictWrongStateResourceSpec{path: path, body: true})
	if err := strictACEvaluationExpectGET(ctx, t, path, []byte(body), true, f.label+" "+f.name+" file baseline"); err != nil {
		return "", err
	}
	return path, nil
}

func (f *strictVersionWrongStateFixture) addCollection(ctx context.Context, t *harness.T, name string) (string, error) {
	path := strictWrongStateChild(f.root, name)
	if err := strictWrongStateAddCollection(ctx, t, f.state, path); err != nil {
		return "", err
	}
	f.addResource(strictWrongStateResourceSpec{path: path, members: true})
	return path, nil
}

func strictWrongStatePreflight(ctx context.Context, t *harness.T, path, label string, additional ...string) ([]string, error) {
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
	tokens := davTokens(response.Headers)
	required := append([]string{"version-control", "checkout-in-place", "version-history"}, additional...)
	for _, token := range required {
		if !hasToken(tokens, token) {
			return nil, strictACEvaluationSkipf("%s OPTIONS omits DAV:%s", label, token)
		}
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return nil, fmt.Errorf("malformed OPTIONS response: %v", err)
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "options-response" {
		return nil, fmt.Errorf("OPTIONS response root is not DAV:options-response")
	}
	sets := strictXMLChildren(root, davNamespace, "version-history-collection-set")
	if len(sets) != 1 {
		return nil, fmt.Errorf("version-history-collection-set count = %d, want one", len(sets))
	}
	base, err := strictVersionLifecycleOptionsBase(t, response, path)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var prefixes []string
	for _, child := range sets[0].Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || len(child.Children) != 0 || strings.TrimSpace(child.Text) == "" {
			return nil, fmt.Errorf("invalid version-history-collection-set href")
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

func (f *strictVersionWrongStateFixture) makeVC(ctx context.Context, t *harness.T, path string, collection bool) (string, string, error) {
	additional := append([]string{}, f.additional...)
	if collection {
		additional = append(additional, "version-controlled-collection")
	}
	prefixes, err := strictWrongStatePreflight(ctx, t, path, f.label+" "+f.name, additional...)
	if err != nil {
		return "", "", err
	}
	f.prefixes = prefixes
	response, err := t.Fixtures.RequestNoRedirect(ctx, "VERSION-CONTROL", strings.TrimPrefix(path, "/"), nil, nil)
	if err != nil {
		return "", "", err
	}
	strictNoteStatus(t, f.label+" "+f.name+" VERSION-CONTROL", response)
	if response.Status != http.StatusOK && response.Status != http.StatusCreated {
		return "", "", fmt.Errorf("VERSION-CONTROL returned HTTP %d, want 200/201", response.Status)
	}
	if err := strictVersionLifecycleResponseBody(response, "version-control-response"); err != nil {
		return "", "", err
	}
	properties := []string{"checked-in", "checked-out", "version-history", "auto-version"}
	if collection {
		properties = append(properties, "eclipsed-set")
	}
	resource, err := strictVersionLifecycleRead(ctx, t, path, f.label+" "+f.name+" VC baseline", properties...)
	if err != nil {
		return "", "", err
	}
	oldPath, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
	if err != nil {
		return "", "", err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
		return "", "", err
	}
	historyPath, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return "", "", err
	}
	f.state.addHistory(historyPath)
	f.state.addVersion(oldPath)
	if !strictVersionLifecyclePrefixMatch(historyPath, prefixes) {
		return "", "", strictACEvaluationSkipf("history %s is outside the preflighted collections", historyPath)
	}
	f.historyByResource[path] = historyPath
	f.currentByResource[path] = oldPath
	f.addResource(strictWrongStateResourceSpec{path: oldPath, body: !collection})
	f.addResource(strictWrongStateResourceSpec{path: historyPath})
	if collection {
		if _, _, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "eclipsed-set", http.StatusOK); err != nil {
			return "", "", err
		}
		version, err := strictVersionLifecycleRead(ctx, t, oldPath, f.label+" "+f.name+" collection version", "version-controlled-binding-set")
		if err != nil {
			return "", "", err
		}
		if _, _, err := strictVersionLifecycleRequireProperty(version.target, davNamespace, "version-controlled-binding-set", http.StatusOK); err != nil {
			return "", "", err
		}
	}
	return oldPath, historyPath, nil
}

func (f *strictVersionWrongStateFixture) checkout(ctx context.Context, t *harness.T, path string) (string, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "CHECKOUT", strings.TrimPrefix(path, "/"), nil, nil)
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, f.label+" "+f.name+" CHECKOUT setup", response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return "", fmt.Errorf("CHECKOUT setup returned HTTP %d, want 200/204", response.Status)
	}
	strictExpectNoCache(t, f.label+" "+f.name+" CHECKOUT setup", response)
	if err := strictVersionLifecycleResponseBody(response, "checkout-response"); err != nil {
		return "", err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, path, f.label+" "+f.name+" checked-out baseline", "checked-in", "checked-out", "predecessor-set", "version-history")
	if err != nil {
		return "", err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-in"); err != nil {
		return "", err
	}
	current, err := strictVersionLifecycleHref(t.Client, resource, "checked-out")
	if err != nil {
		return "", err
	}
	if err := strictVersionLifecycleExpectHrefs(t.Client, resource, "predecessor-set", current); err != nil {
		return "", err
	}
	f.currentByResource[path] = current
	return current, nil
}

func strictWrongStateLocation(t *harness.T, response *client.Response, target, history, current string) (string, error) {
	location := strings.TrimSpace(response.Headers.Get("Location"))
	parsed, err := url.Parse(location)
	if location == "" || err != nil || !parsed.IsAbs() || parsed.Host == "" {
		return "", fmt.Errorf("CHECKIN Location = %q, want an absolute HTTP(S) URL", location)
	}
	base, err := strictVersionLifecycleOptionsBase(t, response, target)
	if err != nil {
		return "", err
	}
	resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, location)
	if err != nil {
		return "", err
	}
	if !sameOrigin {
		return "", strictACEvaluationSkipf("cross-origin CHECKIN Location was not dereferenced")
	}
	path := strictPrincipalMatchPath(resolved.EscapedPath())
	if path == target || path == history || path == current {
		return "", fmt.Errorf("CHECKIN Location reused %s", path)
	}
	return path, nil
}

func (f *strictVersionWrongStateFixture) checkin(ctx context.Context, t *harness.T, path, body string) (string, error) {
	if _, err := f.checkout(ctx, t, path); err != nil {
		return "", err
	}
	put, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", strings.TrimPrefix(path, "/"), []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, f.label+" "+f.name+" checked-out PUT", put)
	if put.Status != http.StatusOK && put.Status != http.StatusCreated && put.Status != http.StatusNoContent {
		return "", fmt.Errorf("checked-out PUT returned HTTP %d", put.Status)
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "CHECKIN", strings.TrimPrefix(path, "/"), nil, nil)
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, f.label+" "+f.name+" CHECKIN setup", response)
	if response.Status != http.StatusOK && response.Status != http.StatusCreated {
		return "", fmt.Errorf("CHECKIN setup returned HTTP %d, want 200/201", response.Status)
	}
	strictExpectNoCache(t, f.label+" "+f.name+" CHECKIN setup", response)
	if err := strictVersionLifecycleResponseBody(response, "checkin-response"); err != nil {
		return "", err
	}
	history := f.historyByResource[path]
	current := f.currentByResource[path]
	newPath, err := strictWrongStateLocation(t, response, path, history, current)
	if err != nil {
		return "", err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, path, f.label+" "+f.name+" checked-in setup", "checked-in", "checked-out", "version-history")
	if err != nil {
		return "", err
	}
	checkedIn, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
	if err != nil {
		return "", err
	}
	if checkedIn != newPath {
		return "", fmt.Errorf("checked-in = %s, want Location %s", checkedIn, newPath)
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
		return "", err
	}
	f.currentByResource[path] = newPath
	f.state.addVersion(newPath)
	f.addResource(strictWrongStateResourceSpec{path: newPath, body: true})
	return newPath, nil
}

func (f *strictVersionWrongStateFixture) capture(ctx context.Context, t *harness.T, baseline bool, label string) (map[string]strictWrongStateResource, error) {
	specs := append([]strictWrongStateResourceSpec(nil), f.resources...)
	sort.Slice(specs, func(i, j int) bool { return specs[i].path < specs[j].path })
	result := map[string]strictWrongStateResource{}
	for _, spec := range specs {
		resource, err := strictWrongStateCaptureResource(ctx, t, spec, label+" "+spec.path)
		if err != nil {
			return nil, err
		}
		if baseline && spec.body && resource.bodyStatus != http.StatusOK {
			return nil, fmt.Errorf("baseline GET %s returned HTTP %d, want 200", spec.path, resource.bodyStatus)
		}
		result[spec.path] = resource
	}
	return result, nil
}

func strictWrongStateCompare(before, after map[string]strictWrongStateResource) error {
	if len(before) != len(after) {
		return fmt.Errorf("snapshot resource count changed from %d to %d", len(before), len(after))
	}
	for path, left := range before {
		right, ok := after[path]
		if !ok {
			return fmt.Errorf("snapshot resource %s disappeared", path)
		}
		if !reflect.DeepEqual(left, right) {
			return fmt.Errorf("snapshot resource %s changed", path)
		}
	}
	return nil
}

func strictWrongStateExpectAbsent(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" absence", response)
	if response.Status != http.StatusNotFound {
		return fmt.Errorf("GET %s returned HTTP %d, want 404", path, response.Status)
	}
	return nil
}

func (f *strictVersionWrongStateFixture) probe(ctx context.Context, t *harness.T, method, path string, body []byte, headers map[string]string, precondition, property string, absent ...string) error {
	label := f.label + " " + f.name + " " + method
	before, err := f.capture(ctx, t, true, label+" before")
	if err != nil {
		return err
	}
	response, requestErr := t.Client.Do(ctx, client.Request{Method: method, Path: path, Body: body, Headers: headers, NoRedirect: true})
	var responseErr error
	if requestErr != nil {
		responseErr = requestErr
	} else {
		strictNoteStatus(t, label, response)
		if method == "PROPPATCH" {
			responseErr = strictWrongStatePropfindError(response, path, property, precondition, t.Client)
		} else {
			responseErr = strictWrongStateTopLevelError(response, precondition)
		}
	}
	after, afterErr := f.capture(ctx, t, false, label+" after")
	if afterErr != nil {
		return afterErr
	}
	if err := strictWrongStateCompare(before, after); err != nil {
		return err
	}
	for _, destination := range absent {
		if err := strictWrongStateExpectAbsent(ctx, t, destination, label); err != nil {
			return err
		}
	}
	return responseErr
}

func strictWrongStateDestination(t *harness.T, path string) (string, error) {
	base, err := strictVersionLifecycleResourceBase(t.Client, path)
	if err != nil {
		return "", err
	}
	if base.Scheme != "http" && base.Scheme != "https" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", fmt.Errorf("unsafe Destination URL %s", base.String())
	}
	return base.String(), nil
}

func strictWrongStateProfileError(t *harness.T, label string, err error) error {
	var transport *url.Error
	if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) || errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return strictWrongStateFail(t, label, err)
}

func strictWrongStateDiscoverHistories(ctx context.Context, t *harness.T, state *strictVersionWrongStateState) {
	label := state.label
	if label == "" {
		label = "19c.9"
	}
	for _, path := range state.paths {
		resource, err := strictVersionLifecycleRead(ctx, t, path, label+" cleanup history discovery", "version-history")
		if err != nil {
			continue
		}
		history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
		if err == nil {
			state.addHistory(history)
		}
	}
	for _, history := range state.historyOrder {
		resource, err := strictVersionLifecycleRead(ctx, t, history, label+" cleanup version discovery", "version-set")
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

func strictWrongStateCleanupLocks(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, label string) error {
	var first error
	for index := len(state.locks) - 1; index >= 0; index-- {
		lock := state.locks[index]
		if lock.restorePredecessor {
			property := `<D:predecessor-set xmlns:D="DAV:">`
			for _, predecessor := range lock.predecessor {
				property += "<D:href>" + xmlEsc(predecessor) + "</D:href>"
			}
			property += "</D:predecessor-set>"
			headers := map[string]string{"Content-Type": "application/xml; charset=utf-8", "If": "<" + lock.path + "> (<" + lock.token + ">)"}
			response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", strings.TrimPrefix(lock.path, "/"), dav.PropPatchSetBody(property), headers)
			if err != nil {
				if first == nil {
					first = err
				}
			} else {
				strictNoteStatus(t, label+" cleanup predecessor restore", response)
				key := strictWrongStatePropertyKey{space: davNamespace, local: "predecessor-set"}
				if err := strictWrongStatePatchSuccess(response, lock.path, key, t.Client); err != nil && first == nil {
					first = fmt.Errorf("cleanup predecessor restore %s: %w", lock.path, err)
				}
			}
		}
		response, err := t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", strings.TrimPrefix(lock.path, "/"), nil, map[string]string{"Lock-Token": "<" + lock.token + ">"})
		if err != nil && first == nil {
			first = err
			continue
		}
		if response != nil && (response.Status < 200 || response.Status >= 300) && response.Status != http.StatusNotFound && first == nil {
			first = fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", lock.path, response.Status)
		}
	}
	return first
}

func strictWrongStateCleanup(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, label string) error {
	state.cleanupAttempted = true
	var first error
	if err := strictWrongStateCleanupLocks(ctx, t, state, label); err != nil {
		first = err
	}
	strictWrongStateDiscoverHistories(ctx, t, state)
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

func strictWrongStateRunCase(ctx context.Context, t *harness.T) (result error) {
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.9 %v", result)
		}
	}()
	state, err := strictWrongStateNewState(ctx, t)
	if err != nil {
		return err
	}
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictWrongStateCleanup(cleanupCtx, t, state, "19c.9 deferred cleanup"); err != nil {
			t.Errorf("19c.9 deferred cleanup: %v", err)
		}
	}()
	applicable := 0
	for _, profile := range strictWrongStateProfiles {
		completed, err := strictWrongStateRunProfile(ctx, t, state, profile)
		if err != nil {
			return err
		}
		if completed {
			applicable++
		}
	}
	if applicable == 0 {
		return strictACEvaluationSkipf("no wrong-state lifecycle profile was applicable")
	}
	if err := strictWrongStateCleanup(ctx, t, state, "19c.9 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.9 completed %d applicable wrong-state lifecycle profiles; generated locks, fixtures, histories, and versions were cleaned", applicable)
	return nil
}
