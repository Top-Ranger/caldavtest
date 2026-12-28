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
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictACLRestrictionFixture struct {
	name     string
	path     string
	sentinel string
	body     []byte
	baseline *strictACLRestrictionResource
	members  map[string]string
}

type strictACLRestrictionState struct {
	home             string
	homeBaseline     map[string]string
	paths            []string
	currentPrincipal string
	sentinel         string
	sentinelBody     []byte
	sentinelBaseline *strictACLRestrictionResource
	secondVisited    bool
	secondIdentity   *strictACEvaluationIdentity
	secondPrincipal  string
	cleaned          bool
	cleanupAttempted bool
}

func strictACLRestrictionFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictACLRestrictionIsSkip(err error) bool {
	return strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported)
}

func strictACLRestrictionChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictACLRestrictionAddCollection(ctx context.Context, t *harness.T, state *strictACLRestrictionState, path string) error {
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictACLRestrictionAddFile(ctx context.Context, t *harness.T, state *strictACLRestrictionState, path string, body []byte) error {
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictACLRestrictionNewState(ctx context.Context, t *harness.T) (*strictACLRestrictionState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.6 original home membership")
	if err != nil {
		return nil, err
	}
	principal, err := strictPrincipalSearchResolve(t.Client, t.Feats.CurrentPrincipal)
	if err != nil {
		return nil, err
	}
	return &strictACLRestrictionState{home: home, homeBaseline: baseline, currentPrincipal: strictPrincipalMatchPath(principal)}, nil
}

func strictACLRestrictionSecondIdentity(ctx context.Context, t *harness.T, state *strictACLRestrictionState) (*strictACEvaluationIdentity, string, error) {
	if state.secondVisited {
		if state.secondIdentity == nil {
			return nil, "", strictACEvaluationSkipf("second-user identity is unavailable")
		}
		return state.secondIdentity, state.secondPrincipal, nil
	}
	state.secondVisited = true
	if t.Client2 == nil {
		return nil, "", strictACEvaluationSkipf("second user is unavailable")
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: "/", Body: dav.PropfindBody(false, "<D:current-user-principal/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, "", err
	}
	target, err := strictACEvaluationResponse(t, t.Client2, response, "/", "19c.6 second-principal discovery")
	if err != nil {
		return nil, "", err
	}
	property, _, err := strictACEvaluationRequireProperty(target, davNamespace, "current-user-principal", http.StatusOK)
	if err != nil {
		return nil, "", err
	}
	hrefs := strictXMLHrefs(property)
	if len(hrefs) != 1 || len(property.Children) != 1 || strings.TrimSpace(hrefs[0]) == "" {
		return nil, "", strictACEvaluationFail(t, "19c.6 second-principal discovery", fmt.Errorf("current-user-principal requires one nonempty href"))
	}
	principal, err := strictPrincipalSearchResolveResponse(t.Client2, response, hrefs[0])
	if err != nil {
		return nil, "", err
	}
	identity := &strictACEvaluationIdentity{matches: map[string]bool{}}
	queue := []string{principal}
	visited := map[string]bool{}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		key := strictPrincipalMatchPath(current)
		if visited[key] {
			continue
		}
		visited[key] = true
		resource, err := strictPrincipalMatchReadResource(ctx, t, t.Client2, key, "19c.6 identity "+key)
		if err != nil {
			return nil, "", err
		}
		resourceType := strictPrincipalMatchProperty(resource, "resourcetype")
		membership := strictPrincipalMatchProperty(resource, "group-membership")
		if !resource.principal || resourceType.code != http.StatusOK || resource.canonical == "" || membership.code != http.StatusOK {
			return nil, "", strictACEvaluationSkipf("second-user identity %s lacks principal resourcetype, principal-URL, or group-membership", key)
		}
		canonical := strictPrincipalMatchPath(resource.canonical)
		if identity.matches[canonical] {
			continue
		}
		identity.matches[canonical] = true
		if len(identity.matches) > 64 {
			return nil, "", strictACEvaluationSkipf("second-user transitive group closure exceeds 64 principals")
		}
		queue = append(queue, resource.memberships...)
	}
	if len(identity.matches) == 0 {
		return nil, "", strictACEvaluationSkipf("second-user identity is empty")
	}
	state.secondIdentity = identity
	state.secondPrincipal = strictPrincipalMatchPath(principal)
	return state.secondIdentity, state.secondPrincipal, nil
}

func strictACLRestrictionNewFixture(ctx context.Context, t *harness.T, state *strictACLRestrictionState, name string) (*strictACLRestrictionFixture, error) {
	path := strictACLRestrictionChild(state.home, t.Fixtures.Path("acl-restrictions-"+name))
	if err := strictACLRestrictionAddCollection(ctx, t, state, path); err != nil {
		return nil, err
	}
	fixture := &strictACLRestrictionFixture{name: name, path: path, sentinel: strictACLRestrictionChild(path, "sentinel.txt"), body: []byte("sentinel-" + name)}
	if err := strictACLRestrictionAddFile(ctx, t, state, fixture.sentinel, fixture.body); err != nil {
		return nil, err
	}
	baseline, err := strictACLRestrictionRead(ctx, t, path, "19c.6 "+name+" baseline")
	if err != nil {
		return nil, err
	}
	fixture.baseline = baseline
	fixture.members, err = strictACEvaluationMembers(ctx, t, path, "19c.6 "+name+" baseline members")
	if err != nil {
		return nil, err
	}
	if err := strictACEvaluationExpectGET(ctx, t, fixture.sentinel, fixture.body, true, "19c.6 "+name+" baseline sentinel"); err != nil {
		return nil, err
	}
	return fixture, nil
}

func strictACLRestrictionVerifyFixture(ctx context.Context, t *harness.T, fixture *strictACLRestrictionFixture, label string) error {
	if err := strictACLRestrictionVerifyUnchanged(ctx, t, fixture.baseline, label+" ACL"); err != nil {
		return err
	}
	if err := strictACEvaluationExpectGET(ctx, t, fixture.sentinel, fixture.body, true, label+" sentinel"); err != nil {
		return err
	}
	members, err := strictACEvaluationMembers(ctx, t, fixture.path, label+" members")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(fixture.members, members) {
		return strictACLRestrictionFail(t, label, fmt.Errorf("member baseline differs"))
	}
	return nil
}

func strictACLRestrictionSend(ctx context.Context, t *harness.T, fixture *strictACLRestrictionFixture, nodes []*strictXMLNode, label string) (*client.Response, error) {
	body, err := strictACLRestrictionRender(nodes)
	if err != nil {
		return nil, err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(fixture.path, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}

func strictACLRestrictionControl(ctx context.Context, t *harness.T, fixture *strictACLRestrictionFixture, label string) error {
	nodes := strictACLRestrictionDirectNodes(fixture.baseline)
	response, err := strictACLRestrictionSend(ctx, t, fixture, nodes, label+" valid control")
	if err != nil {
		return err
	}
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictACEvaluationSkipf("%s valid ACL control returned HTTP %d", label, response.Status)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return strictACLRestrictionFail(t, label+" valid control", fmt.Errorf("returned HTTP %d, want 200/204", response.Status))
	}
	_, err = strictACLRestrictionVerifyAccepted(ctx, t, fixture.baseline, nodes, label+" valid control read-back")
	return err
}

func strictACLRestrictionReset(ctx context.Context, t *harness.T, fixture *strictACLRestrictionFixture, label string) error {
	nodes := strictACLRestrictionDirectNodes(fixture.baseline)
	response, err := strictACLRestrictionSend(ctx, t, fixture, nodes, label+" reset")
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return strictACLRestrictionFail(t, label+" reset", fmt.Errorf("returned HTTP %d, want 200/204", response.Status))
	}
	return strictACLRestrictionVerifyUnchanged(ctx, t, fixture.baseline, label+" reset read-back")
}

func strictACLRestrictionSendProbe(ctx context.Context, t *harness.T, fixture *strictACLRestrictionFixture, expected string, nodes []*strictXMLNode, adaptive bool, label string) (bool, error) {
	response, err := strictACLRestrictionSend(ctx, t, fixture, nodes, label)
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusOK || response.Status == http.StatusNoContent {
		_, verifyErr := strictACLRestrictionVerifyAccepted(ctx, t, fixture.baseline, nodes, label+" accepted read-back")
		resetErr := strictACLRestrictionReset(ctx, t, fixture, label+" accepted")
		stateErr := strictACLRestrictionVerifyFixture(ctx, t, fixture, label+" accepted restored")
		if verifyErr != nil {
			return true, verifyErr
		}
		if resetErr != nil {
			return true, resetErr
		}
		if stateErr != nil {
			return true, stateErr
		}
		if adaptive {
			t.Notef("19c.6 %s is not applicable because the adaptive probe was accepted and restored", label)
			return false, nil
		}
		return true, strictACLRestrictionFail(t, label, fmt.Errorf("returned HTTP %d for a required rejection", response.Status))
	}
	if response.Status != http.StatusForbidden && response.Status != http.StatusConflict {
		stateErr := strictACLRestrictionVerifyFixture(ctx, t, fixture, label+" status read-back")
		if stateErr != nil {
			return true, stateErr
		}
		if adaptive {
			t.Notef("19c.6 %s is inconclusive after HTTP %d", label, response.Status)
			return false, nil
		}
		return true, strictACLRestrictionFail(t, label, fmt.Errorf("returned HTTP %d, want 403/409", response.Status))
	}
	matched, actual, parseErr := strictACLRestrictionParseError(response, expected)
	stateErr := strictACLRestrictionVerifyFixture(ctx, t, fixture, label+" rejection read-back")
	if stateErr != nil {
		return true, stateErr
	}
	if parseErr != nil {
		if adaptive {
			t.Notef("19c.6 %s has an inconclusive error response: %v", label, parseErr)
			return false, nil
		}
		return true, strictACLRestrictionFail(t, label, parseErr)
	}
	if !matched {
		if adaptive {
			t.Notef("19c.6 %s is inconclusive because the server returned DAV:%v instead of DAV:%s", label, actual, expected)
			return false, nil
		}
		return true, strictACLRestrictionFail(t, label, fmt.Errorf("returned preconditions %v, want DAV:%s", actual, expected))
	}
	return true, nil
}

func strictACLRestrictionProbe(ctx context.Context, t *harness.T, fixture *strictACLRestrictionFixture, expected string, nodes []*strictXMLNode, adaptive bool, label string) (bool, error) {
	if err := strictACLRestrictionControl(ctx, t, fixture, label); err != nil {
		return false, err
	}
	return strictACLRestrictionSendProbe(ctx, t, fixture, expected, nodes, adaptive, label)
}

func strictACLRestrictionRunProfile(ctx context.Context, t *harness.T, state *strictACLRestrictionState, name string, run func(*strictACLRestrictionFixture) (bool, error)) (bool, error) {
	fixture, err := strictACLRestrictionNewFixture(ctx, t, state, name)
	var applicable bool
	if err == nil {
		applicable, err = run(fixture)
	}
	if strictACLRestrictionIsSkip(err) {
		t.Notef("19c.6 %s SKIP: %v", name, err)
		return false, nil
	}
	return applicable, err
}

func strictACLRestrictionVerifyGlobalSentinel(ctx context.Context, t *harness.T, state *strictACLRestrictionState, label string) error {
	if err := strictACEvaluationExpectGET(ctx, t, state.sentinel, state.sentinelBody, true, label+" global sentinel GET"); err != nil {
		return err
	}
	after, err := strictACLRestrictionRead(ctx, t, state.sentinel, label+" global sentinel ACL")
	if err != nil {
		return err
	}
	equal, err := strictACLRestrictionEqual(state.sentinelBaseline, after, t.Client)
	if err != nil {
		return err
	}
	if !equal {
		return strictACLRestrictionFail(t, label, fmt.Errorf("unrelated global sentinel baseline differs"))
	}
	return nil
}

func strictACLRestrictionCleanup(ctx context.Context, t *harness.T, state *strictACLRestrictionState, label string) error {
	state.cleanupAttempted = true
	var first error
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
		first = strictACLRestrictionFail(t, label, fmt.Errorf("original home membership differs after cleanup"))
	}
	if first != nil {
		return first
	}
	state.cleaned = true
	return nil
}

func strictACLRestrictionRunCase(ctx context.Context, t *harness.T) (result error) {
	state, err := strictACLRestrictionNewState(ctx, t)
	if err != nil {
		if strictACEvaluationIsSkip(err) {
			return harness.NotApplicablef("19c.6 %v", err)
		}
		return err
	}
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.6 %v", result)
		}
	}()
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictACLRestrictionCleanup(cleanupCtx, t, state, "19c.6 deferred cleanup"); err != nil {
			t.Errorf("19c.6 deferred cleanup: %v", err)
		}
	}()
	state.sentinel = strictACLRestrictionChild(state.home, t.Fixtures.Path("acl-restrictions-global-sentinel")+".txt")
	state.sentinelBody = []byte("global-sentinel")
	if err := strictACLRestrictionAddFile(ctx, t, state, state.sentinel, state.sentinelBody); err != nil {
		return err
	}
	state.sentinelBaseline, err = strictACLRestrictionRead(ctx, t, state.sentinel, "19c.6 global sentinel baseline")
	if err != nil {
		return err
	}
	applicable, err := strictACLRestrictionProfiles(ctx, t, state)
	if err != nil {
		return err
	}
	if applicable == 0 {
		return harness.NotApplicablef("19c.6 no ACL precondition profile was applicable")
	}
	if err := strictACLRestrictionVerifyGlobalSentinel(ctx, t, state, "19c.6 final"); err != nil {
		return err
	}
	if err := strictACLRestrictionCleanup(ctx, t, state, "19c.6 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.6 completed %d applicable ACL precondition profiles with valid controls and original baseline restoration", applicable)
	return nil
}
