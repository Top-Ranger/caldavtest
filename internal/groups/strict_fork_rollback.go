package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictForkRollbackCaseID = "19c.14a-auto-version-fork-rollback-matrix"
const strictForkRollbackLabel = "19c.14a"

type strictForkRollbackState struct {
	*strictVersionWrongStateState
	controlled map[string]bool
	working    map[string]bool
	sentinels  map[string]string
	completed  int
}

type strictForkRollbackProfile struct {
	name    string
	working bool
	run     func(context.Context, *harness.T, *strictForkRollbackState, *strictVersionWrongStateFixture) error
}

func strictForkRollbackNewState(ctx context.Context, t *harness.T) (*strictForkRollbackState, error) {
	base, err := strictWrongStateNewStateLabel(ctx, t, strictForkRollbackLabel)
	if err != nil {
		return nil, err
	}
	return &strictForkRollbackState{
		strictVersionWrongStateState: base,
		controlled:                   map[string]bool{},
		working:                      map[string]bool{},
		sentinels:                    map[string]string{},
	}, nil
}

func strictForkRollbackProfileError(t *harness.T, label string, err error) error {
	var transport *url.Error
	if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) || errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	t.Errorf("%s: %v", label, err)
	return err
}

func strictForkRollbackRunProfile(ctx context.Context, t *harness.T, state *strictForkRollbackState, profile strictForkRollbackProfile) (bool, error) {
	additional := []string{}
	if profile.working {
		additional = append(additional, "working-resource")
	}
	fixture, err := strictWrongStateNewFixtureLabel(ctx, t, state.strictVersionWrongStateState, profile.name, strictForkRollbackLabel, "fork-rollback-", additional...)
	if err == nil {
		sentinel := strictWrongStateChild(fixture.root, "sentinel.txt")
		state.sentinels[sentinel] = "sentinel-" + profile.name
		err = profile.run(ctx, t, state, fixture)
	}
	if err != nil {
		if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) {
			t.Notef("19c.14a reduced coverage: %s: %v", profile.name, err)
			return false, nil
		}
		return false, strictForkRollbackProfileError(t, strictForkRollbackLabel+" "+profile.name, err)
	}
	t.Notef("19c.14a completed %s", profile.name)
	return true, nil
}

func strictForkRollbackRunCase(ctx context.Context, t *harness.T) error {
	return strictForkRollbackRunProfiles(ctx, t, strictForkRollbackProfiles)
}

func strictForkRollbackRunProfiles(ctx context.Context, t *harness.T, profiles []strictForkRollbackProfile) (result error) {
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.14a %v", result)
		}
	}()
	state, err := strictForkRollbackNewState(ctx, t)
	if err != nil {
		return err
	}
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictForkRollbackCleanup(cleanupCtx, t, state, "19c.14a deferred cleanup"); err != nil {
			t.Errorf("19c.14a deferred cleanup: %v", err)
		}
	}()
	for _, profile := range profiles {
		completed, err := strictForkRollbackRunProfile(ctx, t, state, profile)
		if err != nil {
			return err
		}
		if completed {
			state.completed++
		}
	}
	if state.completed == 0 {
		return strictACEvaluationSkipf("no fork/rollback profile was applicable")
	}
	if err := strictForkRollbackCleanup(ctx, t, state, "19c.14a explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.14a completed %d applicable fork/rollback profiles; generated locks, working resources, fixtures, histories, and versions were cleaned", state.completed)
	return nil
}

func strictForkRollbackVerifySentinels(ctx context.Context, t *harness.T, state *strictForkRollbackState, label string) error {
	paths := make([]string, 0, len(state.sentinels))
	for path := range state.sentinels {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		body := state.sentinels[path]
		if err := strictACEvaluationExpectGET(ctx, t, path, []byte(body), true, label+" sentinel "+path); err != nil {
			return err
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

func strictForkRollbackLockTokens(resource *strictVersionLifecycleResource) []string {
	node, _, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "lockdiscovery", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil
	}
	return strictAutoVersionLockTokens(node)
}

func strictForkRollbackPrepareLocks(ctx context.Context, t *harness.T, state *strictForkRollbackState, label string) error {
	locks := state.locks
	state.locks = nil
	var first error
	for index := len(locks) - 1; index >= 0; index-- {
		lock := locks[index]
		resource, err := strictVersionLifecycleRead(ctx, t, lock.path, label+" lock readback "+lock.path, "lockdiscovery")
		if err != nil {
			continue
		}
		tokens := strictForkRollbackLockTokens(resource)
		present := false
		for _, token := range tokens {
			if token == lock.token {
				present = true
			}
		}
		if !present {
			continue
		}
		headers := map[string]string{}
		if lock.restorePredecessor {
			property := `<D:predecessor-set xmlns:D="DAV:">`
			for _, predecessor := range lock.predecessor {
				property += "<D:href>" + xmlEsc(predecessor) + "</D:href>"
			}
			property += "</D:predecessor-set>"
			headers = map[string]string{"Content-Type": "application/xml; charset=utf-8", "If": "<" + lock.path + "> (<" + lock.token + ">)"}
			response, err := t.Client.Do(ctx, client.Request{Method: "PROPPATCH", Path: lock.path, Body: dav.PropPatchSetBody(property), Headers: headers, NoRedirect: true})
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
		response, err := t.Client.Do(ctx, client.Request{Method: "UNLOCK", Path: lock.path, Headers: map[string]string{"Lock-Token": "<" + lock.token + ">"}, NoRedirect: true})
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		strictNoteStatus(t, label+" cleanup UNLOCK", response)
		if response.Status < 200 || response.Status >= 300 {
			if first == nil {
				first = fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", lock.path, response.Status)
			}
			continue
		}
		resource, err = strictVersionLifecycleRead(ctx, t, lock.path, label+" cleanup lock verification "+lock.path, "lockdiscovery")
		if err == nil {
			for _, token := range strictForkRollbackLockTokens(resource) {
				if token == lock.token && first == nil {
					first = fmt.Errorf("cleanup lock %s remains on %s", lock.token, lock.path)
				}
			}
		}
	}
	return first
}

func strictForkRollbackPrepareCheckedOut(ctx context.Context, t *harness.T, state *strictForkRollbackState, label string) error {
	paths := make([]string, 0, len(state.controlled))
	for path := range state.controlled {
		paths = append(paths, path)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	var first error
	for _, path := range paths {
		resource, err := strictVersionLifecycleRead(ctx, t, path, label+" checked-out readback "+path, "checked-in", "checked-out", "predecessor-set", "lockdiscovery")
		if err != nil {
			continue
		}
		_, status, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "checked-out", http.StatusOK, http.StatusNotFound)
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		if status == http.StatusNotFound {
			continue
		}
		headers := map[string]string{}
		tokens := strictForkRollbackLockTokens(resource)
		if len(tokens) != 0 {
			headers["If"] = "<" + path + "> (<" + tokens[0] + ">)"
		}
		response, err := t.Client.Do(ctx, client.Request{Method: "UNCHECKOUT", Path: path, Headers: headers, NoRedirect: true})
		if err != nil {
			if first == nil {
				first = err
			}
			continue
		}
		strictNoteStatus(t, label+" cleanup UNCHECKOUT", response)
		if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
			if first == nil {
				first = fmt.Errorf("cleanup UNCHECKOUT %s returned HTTP %d", path, response.Status)
			}
			continue
		}
		resource, err = strictVersionLifecycleRead(ctx, t, path, label+" cleanup checked-in verification "+path, "checked-in", "checked-out")
		if err == nil {
			if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil && first == nil {
				first = err
			}
			if _, err := strictVersionLifecycleHref(t.Client, resource, "checked-in"); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

func strictForkRollbackCleanup(ctx context.Context, t *harness.T, state *strictForkRollbackState, label string) error {
	state.cleanupAttempted = true
	var first error
	if err := strictForkRollbackVerifySentinels(ctx, t, state, label); err != nil {
		first = err
	}
	if err := strictForkRollbackPrepareLocks(ctx, t, state, label); err != nil && first == nil {
		first = err
	}
	if err := strictForkRollbackPrepareCheckedOut(ctx, t, state, label); err != nil && first == nil {
		first = err
	}
	if err := strictWrongStateCleanup(ctx, t, state.strictVersionWrongStateState, label); err != nil && first == nil {
		first = err
	}
	return first
}

func strictForkRollbackRequest(ctx context.Context, t *harness.T, method, path string, body []byte, headers map[string]string, label string) (*client.Response, error) {
	response, err := t.Client.Do(ctx, client.Request{Method: method, Path: path, Body: body, Headers: headers, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label, response)
	return response, nil
}

func strictForkRollbackRemoveResource(fixture *strictVersionWrongStateFixture, path string) {
	resources := fixture.resources[:0]
	for _, spec := range fixture.resources {
		if spec.path != path {
			resources = append(resources, spec)
		}
	}
	fixture.resources = resources
	delete(fixture.currentByResource, path)
	delete(fixture.historyByResource, path)
}

func strictForkRollbackContains(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func strictForkRollbackExpectContains(t *harness.T, resource *strictVersionLifecycleResource, local, expected, label string) error {
	values, err := strictVersionLifecycleHrefs(t.Client, resource, local)
	if err != nil {
		return err
	}
	if !strictForkRollbackContains(values, expected) {
		return fmt.Errorf("%s DAV:%s = %v, want it to contain %s", label, local, values, expected)
	}
	return nil
}

func strictForkRollbackBody(operation string, forkOK bool) []byte {
	if !forkOK {
		return nil
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:` + operation + ` xmlns:D="DAV:"><D:fork-ok/></D:` + operation + `>`)
}

func strictForkRollbackTokenHeader(path, token string) map[string]string {
	return map[string]string{"If": "<" + path + "> (<" + token + ">)"}
}
