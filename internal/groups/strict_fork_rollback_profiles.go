package groups

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictForkRollbackGraph struct {
	target        string
	history       string
	policyVersion string
	successor     string
	working       string
}

func strictForkRollbackNewVC(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) (string, string, string, error) {
	target, err := fixture.addFile(ctx, t, "target.txt", "v1", "blue")
	if err != nil {
		return "", "", "", err
	}
	state.controlled[target] = true
	oldest, history, err := fixture.makeVC(ctx, t, target, false)
	if err != nil {
		return "", "", "", err
	}
	if !strictVersionLifecyclePrefixMatch(oldest, fixture.prefixes) || !strictVersionLifecyclePrefixMatch(history, fixture.prefixes) {
		return "", "", "", strictACEvaluationSkipf("initial version or history is outside the preflighted collections")
	}
	return target, oldest, history, nil
}

func strictForkRollbackForkValue(ctx context.Context, t *harness.T, path, local, label string) (string, error) {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, local)
	if err != nil {
		return "", err
	}
	return strictVersionLifecycleFork(resource, local)
}

func strictForkRollbackExpectFork(ctx context.Context, t *harness.T, path, local, policy, label string) error {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, local)
	if err != nil {
		return err
	}
	value, err := strictVersionLifecycleFork(resource, local)
	if err != nil {
		return err
	}
	node, err := strictVersionLifecycleProperty(resource, davNamespace, local, http.StatusOK)
	if err != nil {
		return err
	}
	for _, child := range node.Children {
		if child.Name.Space == davNamespace && child.Name.Local == policy {
			return nil
		}
	}
	return fmt.Errorf("%s DAV:%s = %s, want exact DAV:%s marker", label, local, value, policy)
}

func strictForkRollbackSetPolicy(ctx context.Context, t *harness.T, fixture *strictVersionWrongStateFixture, path, local, policy string) error {
	label := strictForkRollbackLabel + " " + fixture.name + " " + local + " setup"
	body := dav.PropPatchSetBody(`<D:` + local + ` xmlns:D="DAV:"><D:` + policy + `/></D:` + local + `>`)
	key := strictWrongStatePropertyKey{space: davNamespace, local: local}
	if err := fixture.patchSetup(ctx, t, path, body, key, nil, label); err != nil {
		return err
	}
	return strictForkRollbackExpectFork(ctx, t, path, local, policy, label+" readback")
}

func strictForkRollbackSetAuto(ctx context.Context, t *harness.T, fixture *strictVersionWrongStateFixture, path, value string) error {
	label := strictForkRollbackLabel + " " + fixture.name + " auto-version setup"
	key := strictWrongStatePropertyKey{space: davNamespace, local: "auto-version"}
	if err := fixture.patchSetup(ctx, t, path, strictWrongStateAutoProperty(value), key, nil, label); err != nil {
		return err
	}
	actual, err := strictWrongStateAutoVersion(ctx, t, path, label+" readback")
	if err != nil {
		return err
	}
	if actual != value {
		return fmt.Errorf("%s DAV:auto-version = %q, want %q", label, actual, value)
	}
	return nil
}

func strictForkRollbackPut(ctx context.Context, t *harness.T, path, body, token, label string) error {
	headers := map[string]string{"Content-Type": "text/plain; charset=utf-8"}
	if token != "" {
		headers["If"] = "<" + path + "> (<" + token + ">)"
	}
	response, err := strictForkRollbackRequest(ctx, t, http.MethodPut, path, []byte(body), headers, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 200/201/204", label, response.Status)
	}
	return nil
}

func strictForkRollbackSetPredecessors(ctx context.Context, t *harness.T, fixture *strictVersionWrongStateFixture, path string, headers map[string]string, predecessors []string, label string) error {
	key := strictWrongStatePropertyKey{space: davNamespace, local: "predecessor-set"}
	if err := fixture.patchSetup(ctx, t, path, strictWrongStatePredecessorProperty(predecessors...), key, headers, label); err != nil {
		return err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, path, label+" readback", "predecessor-set")
	if err != nil {
		return err
	}
	return strictVersionLifecycleExpectHrefs(t.Client, resource, "predecessor-set", predecessors...)
}

func strictForkRollbackCheckin(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, path, body, color string, forkOK bool, predecessors []string, forkLocal, forkPolicy string) (string, error) {
	label := strictForkRollbackLabel + " " + fixture.name + " CHECKIN"
	history := fixture.historyByResource[path]
	current := fixture.currentByResource[path]
	headers := map[string]string{}
	if forkOK {
		headers["Content-Type"] = "application/xml; charset=utf-8"
	}
	response, err := strictForkRollbackRequest(ctx, t, "CHECKIN", path, strictForkRollbackBody("checkin", forkOK), headers, label)
	if err != nil {
		return "", err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusCreated {
		return "", fmt.Errorf("%s returned HTTP %d, want 200/201", label, response.Status)
	}
	strictExpectNoCache(t, label, response)
	if err := strictVersionLifecycleResponseBody(response, "checkin-response"); err != nil {
		return "", err
	}
	newPath, err := strictForkRollbackLocation(t, response, path)
	if err != nil {
		return "", err
	}
	if newPath == path || newPath == history || newPath == current || state.known[newPath] || state.versions[newPath] || state.histories[newPath] {
		return "", fmt.Errorf("%s Location %s reused a known lifecycle URL", label, newPath)
	}
	if !strictVersionLifecyclePrefixMatch(newPath, fixture.prefixes) {
		return "", strictACEvaluationSkipf("new version URL %s is outside the preflighted same-origin collections", newPath)
	}
	state.addVersion(newPath)
	fixture.addResource(strictWrongStateResourceSpec{path: newPath, body: true})
	resource, err := strictVersionLifecycleRead(ctx, t, newPath, label+" new version", "version-name", "predecessor-set", "successor-set", "checkout-set", "version-history", "checkout-fork", "checkin-fork")
	if err != nil {
		return "", err
	}
	if _, err := strictVersionLifecycleName(resource); err != nil {
		return "", err
	}
	actualHistory, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return "", err
	}
	if actualHistory != history {
		return "", fmt.Errorf("%s new version history = %s, want %s", label, actualHistory, history)
	}
	if err := strictVersionLifecycleExpectHrefs(t.Client, resource, "predecessor-set", predecessors...); err != nil {
		return "", err
	}
	actualColor, err := strictVersionLifecycleColor(resource)
	if err != nil {
		return "", err
	}
	if actualColor != color {
		return "", fmt.Errorf("%s new version color = %q, want %q", label, actualColor, color)
	}
	get, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: newPath, NoRedirect: true})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, label+" new version GET", get)
	if get.Status != http.StatusOK || string(get.Body) != body {
		return "", fmt.Errorf("%s new version GET returned HTTP %d body %q, want 200 body %q", label, get.Status, get.Body, body)
	}
	if forkLocal != "" {
		if err := strictForkRollbackExpectFork(ctx, t, newPath, forkLocal, forkPolicy, label+" new version fork"); err != nil {
			return "", err
		}
	}
	if state.working[path] {
		if err := strictForkRollbackExpectAbsent(ctx, t, path, label+" working resource"); err != nil {
			return "", err
		}
		state.working[path] = false
		strictForkRollbackRemoveResource(fixture, path)
	} else {
		controlled, err := strictVersionLifecycleRead(ctx, t, path, label+" controlled readback", "checked-in", "checked-out", "version-history")
		if err != nil {
			return "", err
		}
		checkedIn, err := strictVersionLifecycleHref(t.Client, controlled, "checked-in")
		if err != nil {
			return "", err
		}
		if checkedIn != newPath {
			return "", fmt.Errorf("%s checked-in = %s, want Location %s", label, checkedIn, newPath)
		}
		if err := strictVersionLifecycleAbsent(controlled, "checked-out"); err != nil {
			return "", err
		}
		fixture.currentByResource[path] = newPath
	}
	return newPath, nil
}

func strictForkRollbackLinearCheckin(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, path, body string) (string, error) {
	current, err := fixture.checkout(ctx, t, path)
	if err != nil {
		return "", err
	}
	label := strictForkRollbackLabel + " " + fixture.name + " checked-out PUT"
	if err := strictForkRollbackPut(ctx, t, path, body, "", label); err != nil {
		return "", err
	}
	return strictForkRollbackCheckin(ctx, t, state, fixture, path, body, "blue", false, []string{current}, "", "")
}

func strictForkRollbackPolicyVersion(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, local, policy string) (strictForkRollbackGraph, error) {
	graph := strictForkRollbackGraph{}
	target, _, history, err := strictForkRollbackNewVC(ctx, t, state, fixture)
	if err != nil {
		return graph, err
	}
	graph.target = target
	graph.history = history
	current, err := fixture.checkout(ctx, t, target)
	if err != nil {
		return graph, err
	}
	if err := strictForkRollbackSetPolicy(ctx, t, fixture, target, local, policy); err != nil {
		return graph, err
	}
	label := strictForkRollbackLabel + " " + fixture.name + " policy checked-out PUT"
	if err := strictForkRollbackPut(ctx, t, target, "v2", "", label); err != nil {
		return graph, err
	}
	graph.policyVersion, err = strictForkRollbackCheckin(ctx, t, state, fixture, target, "v2", "blue", false, []string{current}, local, policy)
	return graph, err
}

func strictForkRollbackDirectCheckout(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, source string, forkOK bool) (string, error) {
	label := strictForkRollbackLabel + " " + fixture.name + " direct CHECKOUT"
	sourceResource, err := strictVersionLifecycleRead(ctx, t, source, label+" source", "version-history", "checkout-set", "checkout-fork", "checkin-fork")
	if err != nil {
		return "", err
	}
	history, err := strictVersionLifecycleHref(t.Client, sourceResource, "version-history")
	if err != nil {
		return "", err
	}
	sourceColor, err := strictVersionLifecycleColor(sourceResource)
	if err != nil {
		return "", err
	}
	sourceGet, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: source, NoRedirect: true})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, label+" source GET", sourceGet)
	if sourceGet.Status != http.StatusOK {
		return "", fmt.Errorf("%s source GET returned HTTP %d, want 200", label, sourceGet.Status)
	}
	headers := map[string]string{}
	if forkOK {
		headers["Content-Type"] = "application/xml; charset=utf-8"
	}
	before, err := fixture.capture(ctx, t, true, label+" before")
	if err != nil {
		return "", err
	}
	response, err := strictForkRollbackRequest(ctx, t, "CHECKOUT", source, strictForkRollbackBody("checkout", forkOK), headers, label)
	if err != nil {
		return "", err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		after, captureErr := fixture.capture(ctx, t, false, label+" refused readback")
		if captureErr != nil {
			return "", captureErr
		}
		if err := strictWrongStateCompare(before, after); err != nil {
			return "", fmt.Errorf("refused setup CHECKOUT changed state: %w", err)
		}
		if response.Status >= 400 && response.Status < 500 || response.Status == http.StatusNotImplemented {
			return "", strictACEvaluationSkipf("%s returned HTTP %d with unchanged state", label, response.Status)
		}
		return "", fmt.Errorf("%s returned HTTP %d, want 200/201/204", label, response.Status)
	}
	strictExpectNoCache(t, label, response)
	if err := strictVersionLifecycleResponseBody(response, "checkout-response"); err != nil {
		return "", err
	}
	working, err := strictForkRollbackLocation(t, response, source)
	if err != nil {
		return "", err
	}
	if working == source || working == history || state.known[working] || state.versions[working] || state.histories[working] {
		return "", fmt.Errorf("%s Location %s reused a known lifecycle URL", label, working)
	}
	for _, spec := range fixture.resources {
		if spec.path == working {
			return "", fmt.Errorf("%s Location %s reused a snapshot URL", label, working)
		}
	}
	state.addPath(working)
	state.working[working] = true
	fixture.historyByResource[working] = history
	fixture.currentByResource[working] = source
	fixture.addResource(strictWrongStateResourceSpec{path: working, body: true, extraProperties: []string{"auto-update"}})
	resource, err := strictVersionLifecycleRead(ctx, t, working, label+" working readback", "checked-in", "checked-out", "predecessor-set", "version-history", "auto-update", "checkout-fork", "checkin-fork")
	if err != nil {
		return "", err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-in"); err != nil {
		return "", err
	}
	if err := strictVersionLifecycleAbsent(resource, "auto-update"); err != nil {
		return "", err
	}
	checkedOut, err := strictVersionLifecycleHref(t.Client, resource, "checked-out")
	if err != nil {
		return "", err
	}
	if checkedOut != source {
		return "", fmt.Errorf("%s checked-out = %s, want %s", label, checkedOut, source)
	}
	if err := strictVersionLifecycleExpectHrefs(t.Client, resource, "predecessor-set", source); err != nil {
		return "", err
	}
	actualHistory, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return "", err
	}
	if actualHistory != history {
		return "", fmt.Errorf("%s working history = %s, want %s", label, actualHistory, history)
	}
	for _, local := range []string{"checkout-fork", "checkin-fork"} {
		expected, err := strictVersionLifecycleFork(sourceResource, local)
		if err != nil {
			return "", err
		}
		actual, err := strictVersionLifecycleFork(resource, local)
		if err != nil {
			return "", err
		}
		if actual != expected {
			return "", fmt.Errorf("%s working %s = %s, want %s", label, local, actual, expected)
		}
	}
	color, err := strictVersionLifecycleColor(resource)
	if err != nil {
		return "", err
	}
	if color != sourceColor {
		return "", fmt.Errorf("%s working color = %q, want %q", label, color, sourceColor)
	}
	get, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: working, NoRedirect: true})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, label+" working GET", get)
	if get.Status != http.StatusOK || string(get.Body) != string(sourceGet.Body) {
		return "", fmt.Errorf("%s working GET returned HTTP %d body %q, want source body %q", label, get.Status, get.Body, sourceGet.Body)
	}
	sourceResource, err = strictVersionLifecycleRead(ctx, t, source, label+" source checkout-set", "checkout-set")
	if err != nil {
		return "", err
	}
	if err := strictForkRollbackExpectContains(t, sourceResource, "checkout-set", working, label); err != nil {
		return "", err
	}
	return working, nil
}

func strictForkRollbackDirectCheckin(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, graph strictForkRollbackGraph, body string) (string, error) {
	newPath, err := strictForkRollbackCheckin(ctx, t, state, fixture, graph.working, body, "blue", false, []string{graph.policyVersion}, "", "")
	if err != nil {
		return "", err
	}
	controlled, err := strictVersionLifecycleRead(ctx, t, graph.target, strictForkRollbackLabel+" "+fixture.name+" target after working CHECKIN", "checked-in", "checked-out")
	if err != nil {
		return "", err
	}
	checkedIn, err := strictVersionLifecycleHref(t.Client, controlled, "checked-in")
	if err != nil {
		return "", err
	}
	if checkedIn != graph.policyVersion {
		return "", fmt.Errorf("working CHECKIN changed controlled checked-in to %s, want %s", checkedIn, graph.policyVersion)
	}
	source, err := strictVersionLifecycleRead(ctx, t, graph.policyVersion, strictForkRollbackLabel+" "+fixture.name+" source successor readback", "successor-set")
	if err != nil {
		return "", err
	}
	if err := strictForkRollbackExpectContains(t, source, "successor-set", newPath, "working CHECKIN"); err != nil {
		return "", err
	}
	return newPath, nil
}

func strictForkRollbackDescendantGraph(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, local, policy string) (strictForkRollbackGraph, error) {
	graph, err := strictForkRollbackPolicyVersion(ctx, t, state, fixture, local, policy)
	if err != nil {
		return graph, err
	}
	graph.working, err = strictForkRollbackDirectCheckout(ctx, t, state, fixture, graph.policyVersion, false)
	if err != nil {
		return graph, err
	}
	label := strictForkRollbackLabel + " " + fixture.name + " working PUT"
	if err := strictForkRollbackPut(ctx, t, graph.working, "v3", "", label); err != nil {
		return graph, err
	}
	graph.successor, err = strictForkRollbackDirectCheckin(ctx, t, state, fixture, graph, "v3")
	return graph, err
}

func strictForkRollbackCheckedOutGraph(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, policy string) (strictForkRollbackGraph, error) {
	graph, err := strictForkRollbackPolicyVersion(ctx, t, state, fixture, "checkout-fork", policy)
	if err != nil {
		return graph, err
	}
	graph.working, err = strictForkRollbackDirectCheckout(ctx, t, state, fixture, graph.policyVersion, false)
	return graph, err
}

func strictForkRollbackLinearForkGraph(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, policy string) (strictForkRollbackGraph, error) {
	graph, err := strictForkRollbackPolicyVersion(ctx, t, state, fixture, "checkin-fork", policy)
	if err != nil {
		return graph, err
	}
	graph.successor, err = strictForkRollbackLinearCheckin(ctx, t, state, fixture, graph.target, "v3")
	if err != nil {
		return graph, err
	}
	current, err := fixture.checkout(ctx, t, graph.target)
	if err != nil {
		return graph, err
	}
	if current != graph.successor {
		return graph, fmt.Errorf("checked-out current = %s, want %s", current, graph.successor)
	}
	label := strictForkRollbackLabel + " " + fixture.name + " fork predecessor setup"
	if err := strictForkRollbackSetPredecessors(ctx, t, fixture, graph.target, nil, []string{graph.policyVersion}, label); err != nil {
		return graph, err
	}
	return graph, nil
}

func strictForkRollbackCheckoutControl(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, graph strictForkRollbackGraph) error {
	label := strictForkRollbackLabel + " " + fixture.name + " fork-ok CHECKOUT control"
	before, err := fixture.capture(ctx, t, true, label+" before")
	if err != nil {
		return err
	}
	response, err := strictForkRollbackRequest(ctx, t, "CHECKOUT", graph.target, strictForkRollbackBody("checkout", true), map[string]string{"Content-Type": "application/xml; charset=utf-8"}, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 200/204", label, response.Status)
	}
	strictExpectNoCache(t, label, response)
	if err := strictVersionLifecycleResponseBody(response, "checkout-response"); err != nil {
		return err
	}
	after, err := fixture.capture(ctx, t, true, label+" after")
	if err != nil {
		return err
	}
	keys := map[string]map[strictWrongStatePropertyKey]bool{
		graph.target: {
			{space: davNamespace, local: "checked-in"}:      true,
			{space: davNamespace, local: "checked-out"}:     true,
			{space: davNamespace, local: "predecessor-set"}: true,
			{space: davNamespace, local: "checkout-fork"}:   true,
			{space: davNamespace, local: "checkin-fork"}:    true,
		},
		graph.policyVersion: {
			{space: davNamespace, local: "checkout-set"}: true,
		},
	}
	if err := strictForkRollbackCompareChanges(before, after, keys, nil); err != nil {
		return fmt.Errorf("fork-ok CHECKOUT changed unrelated state: %w", err)
	}
	resource, err := strictVersionLifecycleRead(ctx, t, graph.target, label+" readback", "checked-in", "checked-out", "predecessor-set", "version-history")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-in"); err != nil {
		return err
	}
	checkedOut, err := strictVersionLifecycleHref(t.Client, resource, "checked-out")
	if err != nil {
		return err
	}
	if checkedOut != graph.policyVersion {
		return fmt.Errorf("%s checked-out = %s, want %s", label, checkedOut, graph.policyVersion)
	}
	if err := strictVersionLifecycleExpectHrefs(t.Client, resource, "predecessor-set", graph.policyVersion); err != nil {
		return err
	}
	fixture.currentByResource[graph.target] = graph.policyVersion
	source, err := strictVersionLifecycleRead(ctx, t, graph.policyVersion, label+" source readback", "checkout-set")
	if err != nil {
		return err
	}
	return strictForkRollbackExpectContains(t, source, "checkout-set", graph.target, label)
}

func strictForkRollbackCheckinControl(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, graph strictForkRollbackGraph, policy string) error {
	label := strictForkRollbackLabel + " " + fixture.name + " fork-ok CHECKIN control"
	before, err := fixture.capture(ctx, t, true, label+" before")
	if err != nil {
		return err
	}
	historyResource, err := strictVersionLifecycleRead(ctx, t, graph.history, label+" history before", "version-set")
	if err != nil {
		return err
	}
	oldVersions, err := strictVersionLifecycleHrefs(t.Client, historyResource, "version-set")
	if err != nil {
		return err
	}
	sourceResource, err := strictVersionLifecycleRead(ctx, t, graph.policyVersion, label+" source before", "successor-set")
	if err != nil {
		return err
	}
	oldSuccessors, err := strictVersionLifecycleHrefs(t.Client, sourceResource, "successor-set")
	if err != nil {
		return err
	}
	newPath, err := strictForkRollbackCheckin(ctx, t, state, fixture, graph.target, "v3", "blue", true, []string{graph.policyVersion}, "checkin-fork", policy)
	if err != nil {
		return err
	}
	after, err := fixture.capture(ctx, t, true, label+" after")
	if err != nil {
		return err
	}
	keys := map[string]map[strictWrongStatePropertyKey]bool{
		graph.target: {
			{space: davNamespace, local: "checked-in"}:      true,
			{space: davNamespace, local: "checked-out"}:     true,
			{space: davNamespace, local: "predecessor-set"}: true,
			{space: davNamespace, local: "checkout-fork"}:   true,
			{space: davNamespace, local: "checkin-fork"}:    true,
		},
		graph.history: {
			{space: davNamespace, local: "version-set"}: true,
		},
		graph.policyVersion: {
			{space: davNamespace, local: "successor-set"}: true,
		},
		graph.successor: {
			{space: davNamespace, local: "checkout-set"}: true,
		},
	}
	if err := strictForkRollbackCompareChanges(before, after, keys, map[string]bool{newPath: true}); err != nil {
		return fmt.Errorf("fork-ok CHECKIN changed unrelated state: %w", err)
	}
	historyResource, err = strictVersionLifecycleRead(ctx, t, graph.history, label+" history after", "version-set")
	if err != nil {
		return err
	}
	for _, version := range append(oldVersions, newPath) {
		if err := strictForkRollbackExpectContains(t, historyResource, "version-set", version, label); err != nil {
			return err
		}
	}
	sourceResource, err = strictVersionLifecycleRead(ctx, t, graph.policyVersion, label+" source after", "successor-set")
	if err != nil {
		return err
	}
	for _, successor := range append(oldSuccessors, newPath) {
		if err := strictForkRollbackExpectContains(t, sourceResource, "successor-set", successor, label); err != nil {
			return err
		}
	}
	return nil
}

func strictForkRollbackExplicitCheckout(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, kind, policy string) error {
	var graph strictForkRollbackGraph
	var err error
	precondition := ""
	if kind == "descendant" {
		graph, err = strictForkRollbackDescendantGraph(ctx, t, state, fixture, "checkout-fork", policy)
		precondition = "checkout-of-version-with-descendant-is-" + policy
	} else {
		graph, err = strictForkRollbackCheckedOutGraph(ctx, t, state, fixture, policy)
		precondition = "checkout-of-checked-out-version-is-" + policy
	}
	if err != nil {
		return err
	}
	probe := strictForkRollbackProbe{method: "CHECKOUT", path: graph.target, precondition: precondition}
	if err := strictForkRollbackProbeRun(ctx, t, fixture, probe); err != nil {
		return err
	}
	if policy == "forbidden" {
		probe.body = strictForkRollbackBody("checkout", true)
		probe.headers = map[string]string{"Content-Type": "application/xml; charset=utf-8"}
		return strictForkRollbackProbeRun(ctx, t, fixture, probe)
	}
	return strictForkRollbackCheckoutControl(ctx, t, state, fixture, graph)
}

func strictForkRollbackExplicitCheckin(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, policy string) error {
	graph, err := strictForkRollbackLinearForkGraph(ctx, t, state, fixture, policy)
	if err != nil {
		return err
	}
	probe := strictForkRollbackProbe{method: "CHECKIN", path: graph.target, precondition: "checkin-fork-" + policy}
	if err := strictForkRollbackProbeRun(ctx, t, fixture, probe); err != nil {
		return err
	}
	if policy == "forbidden" {
		probe.body = strictForkRollbackBody("checkin", true)
		probe.headers = map[string]string{"Content-Type": "application/xml; charset=utf-8"}
		return strictForkRollbackProbeRun(ctx, t, fixture, probe)
	}
	return strictForkRollbackCheckinControl(ctx, t, state, fixture, graph, policy)
}

func strictForkRollbackAutomaticCheckout(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, method, policy string) error {
	graph, err := strictForkRollbackDescendantGraph(ctx, t, state, fixture, "checkout-fork", policy)
	if err != nil {
		return err
	}
	if err := strictForkRollbackSetAuto(ctx, t, fixture, graph.target, "checkout-checkin"); err != nil {
		return err
	}
	probe := strictForkRollbackProbe{method: method, path: graph.target, precondition: "checkout-of-version-with-descendant-is-" + policy}
	if method == http.MethodPut {
		probe.body = []byte("blocked-" + fixture.name)
		probe.headers = map[string]string{"Content-Type": "text/plain; charset=utf-8"}
	} else {
		probe.body = strictWrongStateColorProperty("red")
		probe.headers = map[string]string{"Content-Type": "application/xml; charset=utf-8"}
		probe.property = "color"
	}
	return strictForkRollbackProbeRun(ctx, t, fixture, probe)
}

func strictForkRollbackAutomaticCheckin(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture, method, policy string) error {
	graph, err := strictForkRollbackDescendantGraph(ctx, t, state, fixture, "checkin-fork", policy)
	if err != nil {
		return err
	}
	if err := strictForkRollbackSetAuto(ctx, t, fixture, graph.target, "checkout-checkin"); err != nil {
		return err
	}
	probe := strictForkRollbackProbe{method: method, precondition: "checkin-fork-" + policy}
	switch method {
	case http.MethodPut:
		probe.path = graph.target
		probe.body = []byte("blocked-" + fixture.name)
		probe.headers = map[string]string{"Content-Type": "text/plain; charset=utf-8"}
	case "PROPPATCH":
		probe.path = graph.target
		probe.body = strictWrongStateColorProperty("red")
		probe.headers = map[string]string{"Content-Type": "application/xml; charset=utf-8"}
		probe.property = "color"
	case "COPY":
		source, err := fixture.addFile(ctx, t, "source.txt", "source", "purple")
		if err != nil {
			return err
		}
		destination, err := strictWrongStateDestination(t, graph.target)
		if err != nil {
			return err
		}
		probe.path = source
		probe.headers = map[string]string{"Destination": destination, "Overwrite": "T", "Depth": "0"}
	default:
		return fmt.Errorf("unknown automatic method %s", method)
	}
	return strictForkRollbackProbeRun(ctx, t, fixture, probe)
}

func strictForkRollbackMixedUpdate(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
	target, oldest, _, err := strictForkRollbackNewVC(ctx, t, state, fixture)
	if err != nil {
		return err
	}
	if err := strictForkRollbackSetAuto(ctx, t, fixture, target, "checkout-checkin"); err != nil {
		return err
	}
	body := []byte(`<?xml version="1.0" encoding="utf-8"?><D:propertyupdate xmlns:D="DAV:" xmlns:X="` + testNamespace + `"><D:set><D:prop><X:color>red</X:color></D:prop></D:set><D:set><D:prop><D:checked-in><D:href>` + xmlEsc(oldest) + `</D:href></D:checked-in></D:prop></D:set></D:propertyupdate>`)
	probe := strictForkRollbackProbe{
		method: "PROPPATCH", path: target, body: body,
		headers:      map[string]string{"Content-Type": "application/xml; charset=utf-8"},
		precondition: "cannot-modify-protected-property", mixed: true,
	}
	return strictForkRollbackProbeRun(ctx, t, fixture, probe)
}

func strictForkRollbackExplicitUnlock(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
	graph, err := strictForkRollbackPolicyVersion(ctx, t, state, fixture, "checkin-fork", "forbidden")
	if err != nil {
		return err
	}
	graph.successor, err = strictForkRollbackLinearCheckin(ctx, t, state, fixture, graph.target, "v3")
	if err != nil {
		return err
	}
	if err := strictForkRollbackSetAuto(ctx, t, fixture, graph.target, "locked-checkout"); err != nil {
		return err
	}
	label := strictForkRollbackLabel + " " + fixture.name + " explicit UNLOCK"
	lock, err := strictForkRollbackLock(ctx, t, fixture, graph.target, 300, label)
	if err != nil {
		return err
	}
	if err := strictForkRollbackPut(ctx, t, graph.target, "locked-v4", lock.token, label+" locked PUT setup"); err != nil {
		return err
	}
	headers := strictForkRollbackTokenHeader(graph.target, lock.token)
	if err := strictForkRollbackSetPredecessors(ctx, t, fixture, graph.target, headers, []string{graph.policyVersion}, label+" predecessor setup"); err != nil {
		return err
	}
	fixture.state.locks[len(fixture.state.locks)-1].predecessor = []string{graph.successor}
	fixture.state.locks[len(fixture.state.locks)-1].restorePredecessor = true
	probe := strictForkRollbackProbe{
		method: "UNLOCK", path: graph.target,
		headers:      map[string]string{"Lock-Token": "<" + lock.token + ">"},
		precondition: "checkin-fork-forbidden", ignoreLock: true,
	}
	return strictForkRollbackProbeRun(ctx, t, fixture, probe)
}

func strictForkRollbackTimeout(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
	target, oldest, _, err := strictForkRollbackNewVC(ctx, t, state, fixture)
	if err != nil {
		return err
	}
	other, err := fixture.addFile(ctx, t, "other.txt", "other", "purple")
	if err != nil {
		return err
	}
	state.controlled[other] = true
	otherVersion, otherHistory, err := fixture.makeVC(ctx, t, other, false)
	if err != nil {
		return err
	}
	if !strictVersionLifecyclePrefixMatch(otherVersion, fixture.prefixes) || !strictVersionLifecyclePrefixMatch(otherHistory, fixture.prefixes) {
		return strictACEvaluationSkipf("other initial version or history is outside the preflighted collections")
	}
	if err := strictForkRollbackSetAuto(ctx, t, fixture, target, "locked-checkout"); err != nil {
		return err
	}
	label := strictForkRollbackLabel + " " + fixture.name + " lock timeout"
	lock, err := strictForkRollbackLock(ctx, t, fixture, target, 2, label)
	if err != nil {
		return err
	}
	delay, err := strictForkRollbackTimeoutDelay(lock, label)
	if err != nil {
		return err
	}
	if err := strictForkRollbackPut(ctx, t, target, "locked-v2", lock.token, label+" locked PUT setup"); err != nil {
		return err
	}
	headers := strictForkRollbackTokenHeader(target, lock.token)
	if err := strictForkRollbackSetPredecessors(ctx, t, fixture, target, headers, []string{otherVersion}, label+" non-tree predecessor setup"); err != nil {
		return err
	}
	fixture.state.locks[len(fixture.state.locks)-1].predecessor = []string{oldest}
	fixture.state.locks[len(fixture.state.locks)-1].restorePredecessor = true
	before, err := fixture.capture(ctx, t, true, label+" before timeout")
	if err != nil {
		return err
	}
	time.Sleep(delay)
	after, err := fixture.capture(ctx, t, false, label+" after timeout")
	if err != nil {
		return err
	}
	if err := strictForkRollbackCompare(before, after, true, nil); err != nil {
		return fmt.Errorf("lock timeout changed versioned state despite failed auto-checkin: %w", err)
	}
	if err := strictForkRollbackExpectLock(ctx, t, target, lock.token, label); err != nil {
		return err
	}
	probe := strictForkRollbackProbe{
		method: "UNLOCK", path: target,
		headers:      map[string]string{"Lock-Token": "<" + lock.token + ">"},
		precondition: "version-history-is-tree", ignoreLock: true,
	}
	return strictForkRollbackProbeRun(ctx, t, fixture, probe)
}

var strictForkRollbackProfiles = []strictForkRollbackProfile{
	{name: "checkout-descendant-forbidden", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackExplicitCheckout(ctx, t, state, fixture, "descendant", "forbidden")
	}},
	{name: "checkout-descendant-discouraged", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackExplicitCheckout(ctx, t, state, fixture, "descendant", "discouraged")
	}},
	{name: "checkout-checked-out-forbidden", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackExplicitCheckout(ctx, t, state, fixture, "checked-out", "forbidden")
	}},
	{name: "checkout-checked-out-discouraged", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackExplicitCheckout(ctx, t, state, fixture, "checked-out", "discouraged")
	}},
	{name: "checkin-forbidden", run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackExplicitCheckin(ctx, t, state, fixture, "forbidden")
	}},
	{name: "checkin-discouraged", run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackExplicitCheckin(ctx, t, state, fixture, "discouraged")
	}},
	{name: "auto-checkout-put-forbidden", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackAutomaticCheckout(ctx, t, state, fixture, http.MethodPut, "forbidden")
	}},
	{name: "auto-checkout-proppatch-discouraged", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackAutomaticCheckout(ctx, t, state, fixture, "PROPPATCH", "discouraged")
	}},
	{name: "auto-checkin-put-forbidden", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackAutomaticCheckin(ctx, t, state, fixture, http.MethodPut, "forbidden")
	}},
	{name: "auto-checkin-proppatch-discouraged", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackAutomaticCheckin(ctx, t, state, fixture, "PROPPATCH", "discouraged")
	}},
	{name: "auto-checkin-copy-forbidden", working: true, run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackAutomaticCheckin(ctx, t, state, fixture, "COPY", "forbidden")
	}},
	{name: "proppatch-update-atomic", run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackMixedUpdate(ctx, t, state, fixture)
	}},
	{name: "unlock-checkin-forbidden-explicit", run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackExplicitUnlock(ctx, t, state, fixture)
	}},
	{name: "unlock-non-tree-timeout", run: func(ctx context.Context, t *harness.T, state *strictForkRollbackState, fixture *strictVersionWrongStateFixture) error {
		return strictForkRollbackTimeout(ctx, t, state, fixture)
	}},
}
