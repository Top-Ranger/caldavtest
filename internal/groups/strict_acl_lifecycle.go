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

const strictACLLifecycleCaseID = "19c.11-acl-move-copy-lock"

type strictACLLifecycleProfile struct {
	name       string
	kind       string
	collection bool
	existing   bool
}

type strictACLLifecycleLock struct {
	path  string
	token string
}

type strictACLLifecycleState struct {
	home             string
	homeBaseline     map[string]string
	secondPrincipal  string
	sentinel         string
	sentinelBody     []byte
	sentinelACL      *strictACLRestrictionResource
	paths            []string
	known            map[string]bool
	locks            []strictACLLifecycleLock
	cleaned          bool
	cleanupAttempted bool
}

type strictACLLifecycleResource struct {
	key        string
	path       string
	collection bool
	body       []byte
	acl        *strictACLRestrictionResource
}

type strictACLLifecycleFixture struct {
	state     *strictACLLifecycleState
	profile   strictACLLifecycleProfile
	name      string
	root      string
	paths     map[string]string
	resources map[string]*strictACLLifecycleResource
	absent    map[string]string
}

type strictACLLifecycleSnapshot struct {
	acl        *strictACLRestrictionResource
	bodyStatus int
	body       []byte
	members    map[string]string
}

type strictACLLifecycleFixtureSnapshot struct {
	resources map[string]strictACLLifecycleSnapshot
	absent    map[string]int
}

var strictACLLifecycleProfiles = []strictACLLifecycleProfile{
	{name: "move-file-new", kind: "move"},
	{name: "move-collection-new", kind: "move", collection: true},
	{name: "move-file-existing", kind: "move", existing: true},
	{name: "copy-file-new", kind: "copy"},
	{name: "copy-collection-new", kind: "copy", collection: true},
	{name: "lock-file", kind: "lock"},
	{name: "lock-collection", kind: "lock", collection: true},
}

func strictACLLifecycleSkipf(format string, args ...any) error {
	return strictACEvaluationSkipf(format, args...)
}

func strictACLLifecycleIsSkip(err error) bool {
	return strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported)
}

func strictACLLifecycleFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictACLLifecycleChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func (s *strictACLLifecycleState) addPath(path string) {
	if s.known[path] {
		return
	}
	s.known[path] = true
	s.paths = append(s.paths, path)
}

func strictACLLifecycleSecondPrincipal(ctx context.Context, t *harness.T) (string, error) {
	if t.Client2 == nil {
		return "", strictACLLifecycleSkipf("second user is unavailable")
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: "/", Body: dav.PropfindBody(false, "<D:current-user-principal/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return "", err
	}
	target, err := strictACEvaluationResponse(t, t.Client2, response, "/", "19c.11 second-principal discovery")
	if err != nil {
		return "", err
	}
	property, _, err := strictACEvaluationRequireProperty(target, davNamespace, "current-user-principal", http.StatusOK)
	if err != nil {
		return "", err
	}
	hrefs := strictXMLHrefs(property)
	if len(hrefs) != 1 || len(property.Children) != 1 || strings.TrimSpace(hrefs[0]) == "" {
		return "", fmt.Errorf("current-user-principal requires one nonempty href")
	}
	resolved, err := strictPrincipalSearchResolveResponse(t.Client2, response, hrefs[0])
	if err != nil {
		return "", err
	}
	return strictPrincipalMatchPath(resolved), nil
}

func strictACLLifecycleNewState(ctx context.Context, t *harness.T) (*strictACLLifecycleState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.11 original home membership")
	if err != nil {
		return nil, err
	}
	principal, err := strictACLLifecycleSecondPrincipal(ctx, t)
	if err != nil {
		return nil, err
	}
	state := &strictACLLifecycleState{home: home, homeBaseline: baseline, secondPrincipal: principal, known: map[string]bool{}, sentinelBody: []byte("acl-lifecycle-original-sentinel")}
	state.sentinel = strictACLLifecycleChild(home, t.Fixtures.Path("acl-lifecycle-sentinel.txt"))
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(state.sentinel, "/"), "text/plain; charset=utf-8", state.sentinelBody); err != nil {
		return nil, err
	}
	state.addPath(state.sentinel)
	state.sentinelACL, err = strictACLRestrictionRead(ctx, t, state.sentinel, "19c.11 original sentinel ACL")
	if err != nil {
		return nil, err
	}
	return state, nil
}

func strictACLLifecycleNewFixture(ctx context.Context, t *harness.T, state *strictACLLifecycleState, profile strictACLLifecycleProfile) (*strictACLLifecycleFixture, error) {
	fixture := &strictACLLifecycleFixture{state: state, profile: profile, name: profile.name, paths: map[string]string{}, resources: map[string]*strictACLLifecycleResource{}, absent: map[string]string{}}
	fixture.root = strictACLLifecycleChild(state.home, t.Fixtures.Path("acl-lifecycle-"+profile.name))
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(fixture.root, "/")); err != nil {
		return nil, err
	}
	state.addPath(fixture.root)
	fixture.paths["root"] = fixture.root
	fixture.resources["root"] = &strictACLLifecycleResource{key: "root", path: fixture.root, collection: true}
	return fixture, nil
}

func strictACLLifecycleAddCollection(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, key, parent, name string) error {
	path := strictACLLifecycleChild(fixture.paths[parent], name)
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	fixture.state.addPath(path)
	fixture.paths[key] = path
	fixture.resources[key] = &strictACLLifecycleResource{key: key, path: path, collection: true}
	return nil
}

func strictACLLifecycleAddFile(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, key, parent, name string, body []byte) error {
	path := strictACLLifecycleChild(fixture.paths[parent], name)
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	fixture.state.addPath(path)
	fixture.paths[key] = path
	fixture.resources[key] = &strictACLLifecycleResource{key: key, path: path, body: append([]byte(nil), body...)}
	return nil
}

func strictACLLifecycleAddAbsent(t *harness.T, fixture *strictACLLifecycleFixture, key, parent, name string) {
	path := strictACLLifecycleChild(fixture.paths[parent], name)
	fixture.paths[key] = path
	fixture.absent[key] = path
	fixture.state.addPath(path)
	t.Fixtures.Track(strings.TrimPrefix(path, "/"))
}

func strictACLLifecycleFullACL(resource *strictACLRestrictionResource) []string {
	return strictACLRestrictionCanonicals(resource.base.aces, nil)
}

func strictACLLifecycleMutableACL(resource *strictACLRestrictionResource) []string {
	direct := true
	return strictACLRestrictionCanonicals(resource.base.aces, &direct)
}

func strictACLLifecycleReadACL(ctx context.Context, t *harness.T, path, label string) (*strictACLRestrictionResource, error) {
	return strictACLRestrictionRead(ctx, t, path, "19c.11 "+label)
}

func strictACLLifecycleApplyACL(ctx context.Context, t *harness.T, baseline *strictACLRestrictionResource, nodes []*strictXMLNode, second bool, token, label string) (*strictACLRestrictionResource, *client.Response, error) {
	body, err := strictACLRestrictionRender(nodes)
	if err != nil {
		return nil, nil, err
	}
	headers := map[string]string{"Content-Type": "application/xml; charset=utf-8"}
	if token != "" {
		headers["If"] = "(<" + token + ">)"
	}
	var response *client.Response
	if second {
		response, err = t.Client2.Do(ctx, client.Request{Method: "ACL", Path: baseline.path, Body: body, Headers: headers, NoRedirect: true})
	} else {
		response, err = t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(baseline.path, "/"), body, headers)
	}
	if err != nil {
		return nil, nil, err
	}
	strictNoteStatus(t, "19c.11 "+label, response)
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return nil, response, nil
	}
	after, err := strictACLRestrictionVerifyAccepted(ctx, t, baseline, nodes, "19c.11 "+label+" read-back")
	if err != nil {
		return nil, response, err
	}
	return after, response, nil
}

func strictACLLifecycleCustomNodes(resource *strictACLRestrictionResource, principal string, lock bool) []*strictXMLNode {
	nodes := append([]*strictXMLNode(nil), strictACLRestrictionDirectNodes(resource)...)
	privileges := []strictACEvaluationKey{{space: davNamespace, local: "read"}}
	if lock {
		privileges = []strictACEvaluationKey{{space: davNamespace, local: "read"}, {space: davNamespace, local: "read-acl"}, {space: davNamespace, local: "write-acl"}}
	}
	nodes = append(nodes, strictACEvaluationMakeACE(principal, true, privileges))
	nodes = append(nodes, strictACEvaluationMakeACE(principal, false, []strictACEvaluationKey{{space: davNamespace, local: "write-content"}}))
	return nodes
}

func strictACLLifecycleCustomize(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, key string, lock bool) error {
	resource := fixture.resources[key]
	baseline, err := strictACLLifecycleReadACL(ctx, t, resource.path, fixture.name+" "+key+" baseline")
	if err != nil {
		return err
	}
	nodes := strictACLLifecycleCustomNodes(baseline, fixture.state.secondPrincipal, lock)
	after, response, err := strictACLLifecycleApplyACL(ctx, t, baseline, nodes, false, "", fixture.name+" "+key+" custom ACL")
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		if response.Status >= 400 && response.Status < 500 {
			return strictACLLifecycleSkipf("custom ACL on %s returned HTTP %d", resource.path, response.Status)
		}
		return fmt.Errorf("custom ACL on %s returned HTTP %d", resource.path, response.Status)
	}
	resource.acl = after
	return nil
}

func strictACLLifecycleCaptureResource(ctx context.Context, t *harness.T, resource *strictACLLifecycleResource, label string) (strictACLLifecycleSnapshot, error) {
	acl, err := strictACLLifecycleReadACL(ctx, t, resource.path, label+" "+resource.key+" ACL")
	if err != nil {
		return strictACLLifecycleSnapshot{}, err
	}
	result := strictACLLifecycleSnapshot{acl: acl}
	if resource.collection {
		members, err := strictACEvaluationMembers(ctx, t, resource.path, "19c.11 "+label+" "+resource.key+" members")
		if err != nil {
			return strictACLLifecycleSnapshot{}, err
		}
		result.members = members
		return result, nil
	}
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: resource.path, NoRedirect: true})
	if err != nil {
		return strictACLLifecycleSnapshot{}, err
	}
	strictNoteStatus(t, "19c.11 "+label+" "+resource.key+" GET", response)
	if response.Status != http.StatusOK {
		return strictACLLifecycleSnapshot{}, fmt.Errorf("%s %s GET returned HTTP %d, want 200", label, resource.key, response.Status)
	}
	result.bodyStatus = response.Status
	result.body = append([]byte(nil), response.Body...)
	return result, nil
}

func strictACLLifecycleCaptureFixture(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, label string) (strictACLLifecycleFixtureSnapshot, error) {
	result := strictACLLifecycleFixtureSnapshot{resources: map[string]strictACLLifecycleSnapshot{}, absent: map[string]int{}}
	keys := make([]string, 0, len(fixture.resources))
	for key := range fixture.resources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		snapshot, err := strictACLLifecycleCaptureResource(ctx, t, fixture.resources[key], label)
		if err != nil {
			return strictACLLifecycleFixtureSnapshot{}, err
		}
		result.resources[key] = snapshot
	}
	absent := make([]string, 0, len(fixture.absent))
	for key := range fixture.absent {
		absent = append(absent, key)
	}
	sort.Strings(absent)
	for _, key := range absent {
		response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: fixture.absent[key], NoRedirect: true})
		if err != nil {
			return strictACLLifecycleFixtureSnapshot{}, err
		}
		strictNoteStatus(t, "19c.11 "+label+" absent "+key, response)
		result.absent[key] = response.Status
	}
	return result, nil
}

func strictACLLifecycleCompareResource(before, after strictACLLifecycleSnapshot, cl *client.Client, label string) error {
	equal, err := strictACLRestrictionEqual(before.acl, after.acl, cl)
	if err != nil {
		return err
	}
	if !equal || before.bodyStatus != after.bodyStatus || !reflect.DeepEqual(before.body, after.body) || !reflect.DeepEqual(before.members, after.members) {
		return fmt.Errorf("%s changed after a refused or read-only operation", label)
	}
	return nil
}

func strictACLLifecycleCompareFixtures(before, after strictACLLifecycleFixtureSnapshot, cl *client.Client, label string) error {
	if !reflect.DeepEqual(before.absent, after.absent) || len(before.resources) != len(after.resources) {
		return fmt.Errorf("%s resource or absence sets changed", label)
	}
	for key, left := range before.resources {
		right, ok := after.resources[key]
		if !ok {
			return fmt.Errorf("%s resource %s disappeared", label, key)
		}
		if err := strictACLLifecycleCompareResource(left, right, cl, label+" "+key); err != nil {
			return err
		}
	}
	return nil
}

func strictACLLifecycleRelativeMembers(members map[string]string, root string) (map[string]string, error) {
	root = strings.TrimRight(strictPrincipalMatchPath(root), "/")
	result := map[string]string{}
	for path, value := range members {
		normalized := strings.TrimRight(strictPrincipalMatchPath(path), "/")
		switch {
		case normalized == root:
			result[""] = value
		case strings.HasPrefix(normalized, root+"/"):
			result[strings.TrimPrefix(normalized, root+"/")] = value
		default:
			return nil, fmt.Errorf("member %s is outside %s", path, root)
		}
	}
	return result, nil
}

func strictACLLifecycleCompareMembers(before, after strictACLLifecycleSnapshot, beforeRoot, afterRoot string) error {
	left, err := strictACLLifecycleRelativeMembers(before.members, beforeRoot)
	if err != nil {
		return err
	}
	right, err := strictACLLifecycleRelativeMembers(after.members, afterRoot)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(left, right) {
		return fmt.Errorf("relative collection membership differs: before %v after %v", left, right)
	}
	return nil
}

func strictACLLifecycleExpectAbsent(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.11 "+label, response)
	if response.Status != http.StatusNotFound {
		return fmt.Errorf("%s GET returned HTTP %d, want 404", label, response.Status)
	}
	return nil
}

func strictACLLifecycleExpectBody(ctx context.Context, t *harness.T, path string, want []byte, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.11 "+label, response)
	if response.Status != http.StatusOK || !reflect.DeepEqual(response.Body, want) {
		return fmt.Errorf("%s returned HTTP %d body %q, want 200 body %q", label, response.Status, response.Body, want)
	}
	return nil
}

func strictACLLifecycleDestination(t *harness.T, path string) (string, error) {
	base, err := strictVersionLifecycleResourceBase(t.Client, path)
	if err != nil {
		return "", err
	}
	if base.Scheme != "http" && base.Scheme != "https" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", fmt.Errorf("unsafe Destination URL %s", base.String())
	}
	return base.String(), nil
}

func strictACLLifecycleVerifySentinel(ctx context.Context, t *harness.T, state *strictACLLifecycleState, label string) error {
	current, err := strictACLLifecycleReadACL(ctx, t, state.sentinel, label+" sentinel ACL")
	if err != nil {
		return err
	}
	equal, err := strictACLRestrictionEqual(state.sentinelACL, current, t.Client)
	if err != nil {
		return err
	}
	if !equal {
		return fmt.Errorf("original sentinel ACL changed")
	}
	return strictACLLifecycleExpectBody(ctx, t, state.sentinel, state.sentinelBody, label+" sentinel")
}

func strictACLLifecycleCleanupLocks(ctx context.Context, t *harness.T, state *strictACLLifecycleState, label string) error {
	var first error
	for index := len(state.locks) - 1; index >= 0; index-- {
		lock := state.locks[index]
		response, err := t.Client.Do(ctx, client.Request{Method: "UNLOCK", Path: lock.path, Headers: map[string]string{"Lock-Token": "<" + lock.token + ">"}, NoRedirect: true})
		if err == nil {
			strictNoteStatus(t, label+" owner UNLOCK", response)
			if response.Status >= 200 && response.Status < 300 || response.Status == http.StatusNotFound {
				continue
			}
		}
		second, secondErr := t.Client2.Do(ctx, client.Request{Method: "UNLOCK", Path: lock.path, Headers: map[string]string{"Lock-Token": "<" + lock.token + ">"}, NoRedirect: true})
		if secondErr == nil {
			strictNoteStatus(t, label+" second UNLOCK", second)
			if second.Status >= 200 && second.Status < 300 || second.Status == http.StatusNotFound {
				continue
			}
		}
		if first == nil {
			if err != nil {
				first = err
			} else if secondErr != nil {
				first = secondErr
			} else {
				first = fmt.Errorf("cleanup UNLOCK %s failed", lock.path)
			}
		}
	}
	return first
}

func strictACLLifecycleCleanup(ctx context.Context, t *harness.T, state *strictACLLifecycleState, label string) error {
	state.cleanupAttempted = true
	var first error
	if err := strictACLLifecycleCleanupLocks(ctx, t, state, label); err != nil {
		first = err
	}
	for index := len(state.paths) - 1; index >= 0; index-- {
		path := state.paths[index]
		if err := strictSharingDeleteVerified(ctx, t.Client, path, label+" "+path); err != nil && first == nil {
			first = err
		}
	}
	members, err := strictACEvaluationMembers(ctx, t, state.home, label+" final home")
	if err != nil {
		if first == nil {
			first = err
		}
	} else if !reflect.DeepEqual(members, state.homeBaseline) && first == nil {
		first = fmt.Errorf("original home membership differs after cleanup")
	}
	if first != nil {
		return first
	}
	state.cleaned = true
	return nil
}

func strictACLLifecycleProfileError(t *harness.T, label string, err error) error {
	var transport *url.Error
	if errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return strictACLLifecycleFail(t, label, err)
}

func strictACLLifecycleRunProfile(ctx context.Context, t *harness.T, state *strictACLLifecycleState, profile strictACLLifecycleProfile) (completed bool, result error) {
	defer func() {
		if strictACLLifecycleIsSkip(result) {
			t.Notef("reduced coverage: %s: %v", profile.name, result)
			completed = false
			result = nil
			return
		}
		if result != nil {
			completed = false
			result = strictACLLifecycleProfileError(t, "19c.11 "+profile.name, result)
		}
	}()
	fixture, err := strictACLLifecycleNewFixture(ctx, t, state, profile)
	if err != nil {
		return false, err
	}
	switch profile.kind {
	case "move":
		err = strictACLLifecycleRunMove(ctx, t, fixture)
	case "copy":
		err = strictACLLifecycleRunCopy(ctx, t, fixture)
	case "lock":
		err = strictACLLifecycleRunLock(ctx, t, fixture)
	default:
		err = fmt.Errorf("unknown profile kind %q", profile.kind)
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func strictACLLifecycleRunCase(ctx context.Context, t *harness.T) (result error) {
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.11 %v", result)
		}
	}()
	state, err := strictACLLifecycleNewState(ctx, t)
	if err != nil {
		return err
	}
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictACLLifecycleCleanup(cleanupCtx, t, state, "19c.11 deferred cleanup"); err != nil {
			t.Errorf("19c.11 deferred cleanup: %v", err)
		}
	}()
	applicable := 0
	for _, profile := range strictACLLifecycleProfiles {
		completed, err := strictACLLifecycleRunProfile(ctx, t, state, profile)
		if err != nil {
			return err
		}
		if completed {
			applicable++
		}
	}
	if applicable == 0 {
		return strictACLLifecycleSkipf("no ACL MOVE/COPY/LOCK profile was applicable")
	}
	if err := strictACLLifecycleVerifySentinel(ctx, t, state, "final"); err != nil {
		return strictACLLifecycleFail(t, "19c.11 final sentinel", err)
	}
	if err := strictACLLifecycleCleanup(ctx, t, state, "19c.11 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.11 completed %d applicable ACL MOVE/COPY/LOCK profiles; generated fixtures and locks were cleaned", applicable)
	return nil
}
