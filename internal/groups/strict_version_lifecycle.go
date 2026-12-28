package groups

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

type strictVersionLifecycleState struct {
	home             string
	homeBaseline     map[string]string
	paths            []string
	root             string
	target           string
	sentinel         string
	sentinelBody     []byte
	sentinelType     string
	prefixes         []string
	baselineType     string
	currentType      string
	historyPath      string
	oldPath          string
	newPath          string
	vcCreated        bool
	cleaned          bool
	cleanupAttempted bool
}

func strictVersionLifecycleFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func strictVersionLifecycleChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictVersionLifecycleNewState(ctx context.Context, t *harness.T) (*strictVersionLifecycleState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.7 original home membership")
	if err != nil {
		return nil, err
	}
	return &strictVersionLifecycleState{home: home, homeBaseline: baseline, sentinelBody: []byte("unrelated-sentinel")}, nil
}

func strictVersionLifecycleAddCollection(ctx context.Context, t *harness.T, state *strictVersionLifecycleState, path string) error {
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictVersionLifecycleAddFile(ctx context.Context, t *harness.T, state *strictVersionLifecycleState, path string, body []byte) error {
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	state.paths = append(state.paths, path)
	return nil
}

func strictVersionLifecycleOptionsBase(t *harness.T, response *client.Response, resource string) (*url.URL, error) {
	if response.URL != nil {
		return response.URL, nil
	}
	return strictVersionLifecycleResourceBase(t.Client, resource)
}

func strictVersionLifecyclePreflight(ctx context.Context, t *harness.T, state *strictVersionLifecycleState) error {
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:options xmlns:D="DAV:"><D:version-history-collection-set/></D:options>`)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", strings.TrimPrefix(state.target, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.7 version-history OPTIONS preflight", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictACEvaluationSkipf("version-history OPTIONS returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK {
		return strictVersionLifecycleFail(t, "19c.7 version-history OPTIONS", fmt.Errorf("returned HTTP %d, want 200", response.Status))
	}
	tokens := davTokens(response.Headers)
	for _, token := range []string{"version-control", "checkout-in-place", "version-history"} {
		if !hasToken(tokens, token) {
			return strictACEvaluationSkipf("target OPTIONS omits DAV:%s", token)
		}
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return strictVersionLifecycleFail(t, "19c.7 version-history OPTIONS", fmt.Errorf("malformed response XML: %v", err))
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "options-response" {
		return strictVersionLifecycleFail(t, "19c.7 version-history OPTIONS", fmt.Errorf("response root is not DAV:options-response"))
	}
	sets := strictXMLChildren(root, davNamespace, "version-history-collection-set")
	if len(sets) != 1 {
		return strictVersionLifecycleFail(t, "19c.7 version-history OPTIONS", fmt.Errorf("version-history-collection-set count = %d, want one", len(sets)))
	}
	base, err := strictVersionLifecycleOptionsBase(t, response, state.target)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, child := range sets[0].Children {
		if child.Name.Space != davNamespace || child.Name.Local != "href" || len(child.Children) != 0 || strings.TrimSpace(child.Text) == "" {
			return strictVersionLifecycleFail(t, "19c.7 version-history OPTIONS", fmt.Errorf("invalid version-history-collection-set href"))
		}
		resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, child.Text)
		if err != nil {
			return strictVersionLifecycleFail(t, "19c.7 version-history OPTIONS", err)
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
	baseline, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.7 versionable baseline", "checked-in", "checked-out", "version-history")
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
	state.baselineType, err = strictVersionLifecycleResourceType(baseline)
	if err != nil {
		return err
	}
	color, err := strictVersionLifecycleColor(baseline)
	if err != nil {
		return err
	}
	if color != "blue" {
		return strictVersionLifecycleFail(t, "19c.7 versionable baseline", fmt.Errorf("color = %q, want blue", color))
	}
	return strictACEvaluationExpectGET(ctx, t, state.target, []byte("v1"), true, "19c.7 versionable baseline GET")
}

func strictVersionLifecycleCheckVC(ctx context.Context, t *harness.T, state *strictVersionLifecycleState, label, checkedIn, checkedOut, history, body, color string) (string, string, error) {
	properties := []string{"checked-in", "checked-out", "version-history"}
	if checkedOut != "" {
		properties = append(properties, "predecessor-set", "checkout-fork", "checkin-fork")
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, label, properties...)
	if err != nil {
		return "", "", err
	}
	if checkedIn != "" {
		actual, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
		if err != nil {
			return "", "", err
		}
		if actual != checkedIn {
			return "", "", strictVersionLifecycleFail(t, label, fmt.Errorf("checked-in = %s, want %s", actual, checkedIn))
		}
		if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
			return "", "", err
		}
	} else {
		if err := strictVersionLifecycleAbsent(resource, "checked-in"); err != nil {
			return "", "", err
		}
		actual, err := strictVersionLifecycleHref(t.Client, resource, "checked-out")
		if err != nil {
			return "", "", err
		}
		if actual != checkedOut {
			return "", "", strictVersionLifecycleFail(t, label, fmt.Errorf("checked-out = %s, want %s", actual, checkedOut))
		}
		if err := strictVersionLifecycleExpectHrefs(t.Client, resource, "predecessor-set", checkedOut); err != nil {
			return "", "", strictVersionLifecycleFail(t, label, err)
		}
	}
	actualHistory, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return "", "", err
	}
	if actualHistory != history {
		return "", "", strictVersionLifecycleFail(t, label, fmt.Errorf("version-history = %s, want %s", actualHistory, history))
	}
	actualType, err := strictVersionLifecycleResourceType(resource)
	if err != nil {
		return "", "", err
	}
	state.currentType = actualType
	actualColor, err := strictVersionLifecycleColor(resource)
	if err != nil {
		return "", "", err
	}
	if actualColor != color {
		return "", "", strictVersionLifecycleFail(t, label, fmt.Errorf("color = %q, want %q", actualColor, color))
	}
	if err := strictACEvaluationExpectGET(ctx, t, state.target, []byte(body), true, label+" GET"); err != nil {
		return "", "", err
	}
	if checkedOut == "" {
		return "", "", nil
	}
	checkoutFork, err := strictVersionLifecycleFork(resource, "checkout-fork")
	if err != nil {
		return "", "", err
	}
	checkinFork, err := strictVersionLifecycleFork(resource, "checkin-fork")
	if err != nil {
		return "", "", err
	}
	return checkoutFork, checkinFork, nil
}

func strictVersionLifecycleCheckVersion(ctx context.Context, t *harness.T, path, label, history string, predecessors, successors, checkouts []string, expectedName, expectedBody, expectedColor, expectedType, expectedCheckoutFork, expectedCheckinFork string) (string, error) {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, "predecessor-set", "successor-set", "checkout-set", "version-name", "version-history", "checkout-fork", "checkin-fork")
	if err != nil {
		return "", err
	}
	for _, item := range []struct {
		local    string
		expected []string
	}{{"predecessor-set", predecessors}, {"successor-set", successors}, {"checkout-set", checkouts}} {
		if err := strictVersionLifecycleExpectHrefs(t.Client, resource, item.local, item.expected...); err != nil {
			return "", strictVersionLifecycleFail(t, label, err)
		}
	}
	actualHistory, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return "", err
	}
	if actualHistory != history {
		return "", strictVersionLifecycleFail(t, label, fmt.Errorf("version-history = %s, want %s", actualHistory, history))
	}
	name, err := strictVersionLifecycleName(resource)
	if err != nil {
		return "", err
	}
	if expectedName != "" && name != expectedName {
		return "", strictVersionLifecycleFail(t, label, fmt.Errorf("version-name = %q, want %q", name, expectedName))
	}
	actualColor, err := strictVersionLifecycleColor(resource)
	if err != nil {
		return "", err
	}
	if actualColor != expectedColor {
		return "", strictVersionLifecycleFail(t, label, fmt.Errorf("color = %q, want %q", actualColor, expectedColor))
	}
	actualType, err := strictVersionLifecycleResourceType(resource)
	if err != nil {
		return "", err
	}
	if actualType != expectedType {
		return "", strictVersionLifecycleFail(t, label, fmt.Errorf("resourcetype differs from the version-controlled resource"))
	}
	checkoutFork, err := strictVersionLifecycleFork(resource, "checkout-fork")
	if err != nil {
		return "", err
	}
	checkinFork, err := strictVersionLifecycleFork(resource, "checkin-fork")
	if err != nil {
		return "", err
	}
	if expectedCheckoutFork != "" && checkoutFork != expectedCheckoutFork || expectedCheckinFork != "" && checkinFork != expectedCheckinFork {
		return "", strictVersionLifecycleFail(t, label, fmt.Errorf("fork properties differ from the checked-out resource"))
	}
	if err := strictACEvaluationExpectGET(ctx, t, path, []byte(expectedBody), true, label+" GET"); err != nil {
		return "", err
	}
	return name, nil
}

func strictVersionLifecycleCheckHistory(ctx context.Context, t *harness.T, path, label string, versions []string, root string) error {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, "version-set", "root-version")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleHistoryType(resource); err != nil {
		return strictVersionLifecycleFail(t, label, err)
	}
	if err := strictVersionLifecycleExpectHrefs(t.Client, resource, "version-set", versions...); err != nil {
		return strictVersionLifecycleFail(t, label, err)
	}
	actualRoot, err := strictVersionLifecycleHref(t.Client, resource, "root-version")
	if err != nil {
		return err
	}
	if actualRoot != root {
		return strictVersionLifecycleFail(t, label, fmt.Errorf("root-version = %s, want %s", actualRoot, root))
	}
	return nil
}

func strictVersionLifecycleMethod(ctx context.Context, t *harness.T, state *strictVersionLifecycleState, method, label, responseLocal string, allowed ...int) (*client.Response, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, strings.TrimPrefix(state.target, "/"), nil, nil)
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
		return nil, strictVersionLifecycleFail(t, label, fmt.Errorf("returned HTTP %d, want %v", response.Status, allowed))
	}
	if err := strictVersionLifecycleResponseBody(response, responseLocal); err != nil {
		return nil, strictVersionLifecycleFail(t, label, err)
	}
	if method == "CHECKOUT" || method == "CHECKIN" {
		strictExpectNoCache(t, label, response)
	}
	return response, nil
}

func strictVersionLifecycleVerifySentinel(ctx context.Context, t *harness.T, state *strictVersionLifecycleState, label string) error {
	if err := strictACEvaluationExpectGET(ctx, t, state.sentinel, state.sentinelBody, true, label+" sentinel GET"); err != nil {
		return err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.sentinel, label+" sentinel properties")
	if err != nil {
		return err
	}
	actualType, err := strictVersionLifecycleResourceType(resource)
	if err != nil {
		return err
	}
	if actualType != state.sentinelType {
		return strictVersionLifecycleFail(t, label, fmt.Errorf("unrelated sentinel resourcetype changed"))
	}
	color, err := strictVersionLifecycleColor(resource)
	if err != nil {
		return err
	}
	if color != "green" {
		return strictVersionLifecycleFail(t, label, fmt.Errorf("unrelated sentinel color = %q, want green", color))
	}
	return nil
}

func strictVersionLifecycleDiscoverHistory(ctx context.Context, t *harness.T, state *strictVersionLifecycleState) {
	if state.historyPath != "" || !state.vcCreated {
		return
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.7 deferred history discovery", "version-history")
	if err != nil {
		return
	}
	history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err == nil {
		state.historyPath = history
	}
}

func strictVersionLifecycleCleanupGET(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusNotFound {
		return fmt.Errorf("%s GET returned HTTP %d, want 404", label, response.Status)
	}
	return nil
}

func strictVersionLifecycleCleanup(ctx context.Context, t *harness.T, state *strictVersionLifecycleState, label string) error {
	state.cleanupAttempted = true
	strictVersionLifecycleDiscoverHistory(ctx, t, state)
	var first error
	for index := len(state.paths) - 1; index >= 0; index-- {
		path := state.paths[index]
		if err := strictSharingDeleteVerified(ctx, t.Client, path, label+" "+path); err != nil && first == nil {
			first = err
		}
	}
	if state.historyPath != "" {
		if err := strictSharingDeleteVerified(ctx, t.Client, state.historyPath, label+" history"); err != nil && first == nil {
			first = err
		} else if first == nil {
			for _, path := range []string{state.oldPath, state.newPath} {
				if path == "" {
					continue
				}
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

func strictVersionLifecycleRunCase(ctx context.Context, t *harness.T) (result error) {
	state, err := strictVersionLifecycleNewState(ctx, t)
	if err != nil {
		if strictACEvaluationIsSkip(err) {
			return harness.NotApplicablef("19c.7 %v", err)
		}
		return err
	}
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.7 %v", result)
		}
	}()
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := strictVersionLifecycleCleanup(cleanupCtx, t, state, "19c.7 deferred cleanup"); err != nil {
			t.Errorf("19c.7 deferred cleanup: %v", err)
		}
	}()
	state.root = strictVersionLifecycleChild(state.home, t.Fixtures.Path("version-lifecycle"))
	if err := strictVersionLifecycleAddCollection(ctx, t, state, state.root); err != nil {
		return err
	}
	state.target = strictVersionLifecycleChild(state.root, "v.txt")
	if err := strictVersionLifecycleAddFile(ctx, t, state, state.target, []byte("v1")); err != nil {
		return err
	}
	state.sentinel = strictVersionLifecycleChild(state.root, "sentinel.txt")
	if err := strictVersionLifecycleAddFile(ctx, t, state, state.sentinel, state.sentinelBody); err != nil {
		return err
	}
	if !strictSetDeadProperty(ctx, t, state.sentinel, "color", "green") || !strictSetDeadProperty(ctx, t, state.target, "color", "blue") {
		return fmt.Errorf("19c.7 dead-property fixture setup failed")
	}
	sentinelResource, err := strictVersionLifecycleRead(ctx, t, state.sentinel, "19c.7 unrelated sentinel baseline")
	if err != nil {
		return err
	}
	state.sentinelType, err = strictVersionLifecycleResourceType(sentinelResource)
	if err != nil {
		return err
	}
	if err := strictVersionLifecyclePreflight(ctx, t, state); err != nil {
		return err
	}
	if err := strictVersionLifecycleRunLifecycle(ctx, t, state); err != nil {
		return strictVersionLifecycleProtocolError(t, err)
	}
	if err := strictVersionLifecycleVerifySentinel(ctx, t, state, "19c.7 final"); err != nil {
		return err
	}
	if err := strictVersionLifecycleCleanup(ctx, t, state, "19c.7 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.7 version-controlled, checked-out, version, and history properties linked exact old/new versions; generated history and versions were cleaned")
	return nil
}
