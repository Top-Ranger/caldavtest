package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"sort"

	"caldavtest/internal/harness"
)

func strictWorkingSorted(values []string) []string {
	result := append([]string{}, values...)
	sort.Strings(result)
	return result
}

func strictWorkingCaptureControlled(ctx context.Context, t *harness.T, state *strictWorkingState) (strictWorkingControlledSnapshot, error) {
	snapshot := strictWorkingControlledSnapshot{}
	resource, err := strictVersionLifecycleRead(ctx, t, state.target, "19c.13 controlled snapshot", "checked-in", "checked-out", "version-history")
	if err != nil {
		return snapshot, err
	}
	snapshot.current, err = strictVersionLifecycleHref(t.Client, resource, "checked-in")
	if err != nil {
		return snapshot, err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-out"); err != nil {
		return snapshot, err
	}
	snapshot.history, err = strictVersionLifecycleHref(t.Client, resource, "version-history")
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
	snapshot.body, err = strictWorkingGET(ctx, t, state.target, "19c.13 controlled snapshot")
	return snapshot, err
}

func strictWorkingCaptureHistory(ctx context.Context, t *harness.T, state *strictWorkingState) (strictWorkingHistorySnapshot, error) {
	snapshot := strictWorkingHistorySnapshot{}
	resource, err := strictVersionLifecycleRead(ctx, t, state.history, "19c.13 history snapshot", "version-set", "root-version")
	if err != nil {
		return snapshot, err
	}
	if err := strictVersionLifecycleHistoryType(resource); err != nil {
		return snapshot, err
	}
	snapshot.versions, err = strictVersionLifecycleHrefs(t.Client, resource, "version-set")
	if err != nil {
		return snapshot, err
	}
	snapshot.root, err = strictVersionLifecycleHref(t.Client, resource, "root-version")
	if err != nil {
		return snapshot, err
	}
	snapshot.resourceType, err = strictVersionLifecycleResourceType(resource)
	if err != nil {
		return snapshot, err
	}
	color, status, err := strictVersionLifecycleRequireProperty(resource.target, testNamespace, "color", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return snapshot, err
	}
	snapshot.colorPresent = status == http.StatusOK
	if snapshot.colorPresent {
		if len(color.Children) != 0 {
			return snapshot, fmt.Errorf("history dead color property contains child elements")
		}
		snapshot.color = color.Text
	}
	return snapshot, nil
}

func strictWorkingCaptureVersion(ctx context.Context, t *harness.T, state *strictWorkingState, path string) (strictWorkingVersionSnapshot, error) {
	snapshot := strictWorkingVersionSnapshot{}
	resource, err := strictVersionLifecycleRead(ctx, t, path, "19c.13 version snapshot "+path, "version-name", "predecessor-set", "successor-set", "checkout-set", "version-history", "checkout-fork", "checkin-fork")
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
	snapshot.checkouts, err = strictVersionLifecycleHrefs(t.Client, resource, "checkout-set")
	if err != nil {
		return snapshot, err
	}
	snapshot.checkoutFork, err = strictVersionLifecycleFork(resource, "checkout-fork")
	if err != nil {
		return snapshot, err
	}
	snapshot.checkinFork, err = strictVersionLifecycleFork(resource, "checkin-fork")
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
	snapshot.body, err = strictWorkingGET(ctx, t, path, "19c.13 version snapshot "+path)
	return snapshot, err
}

func strictWorkingCaptureResource(ctx context.Context, t *harness.T, state *strictWorkingState, path string) (strictWorkingResourceSnapshot, error) {
	snapshot := strictWorkingResourceSnapshot{}
	resource, err := strictVersionLifecycleRead(ctx, t, path, "19c.13 working snapshot "+path, "checked-in", "checked-out", "predecessor-set", "auto-update", "checkout-fork", "checkin-fork")
	if err != nil {
		return snapshot, err
	}
	if err := strictVersionLifecycleAbsent(resource, "checked-in"); err != nil {
		return snapshot, err
	}
	snapshot.source, err = strictVersionLifecycleHref(t.Client, resource, "checked-out")
	if err != nil {
		return snapshot, err
	}
	snapshot.predecessors, err = strictVersionLifecycleHrefs(t.Client, resource, "predecessor-set")
	if err != nil {
		return snapshot, err
	}
	_, status, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "auto-update", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return snapshot, err
	}
	snapshot.autoUpdatePresent = status == http.StatusOK
	if snapshot.autoUpdatePresent {
		values, err := strictVersionLifecycleHrefs(t.Client, resource, "auto-update")
		if err != nil {
			return snapshot, err
		}
		if len(values) != 1 {
			return snapshot, fmt.Errorf("working %s auto-update href count = %d, want one", path, len(values))
		}
		snapshot.autoUpdate = values[0]
	}
	snapshot.checkoutFork, err = strictVersionLifecycleFork(resource, "checkout-fork")
	if err != nil {
		return snapshot, err
	}
	snapshot.checkinFork, err = strictVersionLifecycleFork(resource, "checkin-fork")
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
	snapshot.body, err = strictWorkingGET(ctx, t, path, "19c.13 working snapshot "+path)
	return snapshot, err
}

func strictWorkingCapture(ctx context.Context, t *harness.T, state *strictWorkingState) (*strictWorkingSystemSnapshot, error) {
	controlled, err := strictWorkingCaptureControlled(ctx, t, state)
	if err != nil {
		return nil, err
	}
	history, err := strictWorkingCaptureHistory(ctx, t, state)
	if err != nil {
		return nil, err
	}
	snapshot := &strictWorkingSystemSnapshot{controlled: controlled, history: history, versions: map[string]strictWorkingVersionSnapshot{}, working: map[string]strictWorkingResourceSnapshot{}}
	for _, path := range state.versions {
		version, err := strictWorkingCaptureVersion(ctx, t, state, path)
		if err != nil {
			return nil, err
		}
		snapshot.versions[path] = version
	}
	for _, path := range state.workingOrder {
		if state.working[path].deleted {
			continue
		}
		working, err := strictWorkingCaptureResource(ctx, t, state, path)
		if err != nil {
			return nil, err
		}
		snapshot.working[path] = working
	}
	return snapshot, nil
}

func strictWorkingExpect(ctx context.Context, t *harness.T, state *strictWorkingState) (*strictWorkingSystemSnapshot, error) {
	snapshot, err := strictWorkingCapture(ctx, t, state)
	if err != nil {
		return nil, err
	}
	if snapshot.controlled.current != state.targetCurrent || snapshot.controlled.history != state.history || snapshot.controlled.body != state.targetBody || snapshot.controlled.color != state.targetColor {
		return nil, fmt.Errorf("controlled baseline = current %s/%s history %s/%s body %q/%q color %q/%q", snapshot.controlled.current, state.targetCurrent, snapshot.controlled.history, state.history, snapshot.controlled.body, state.targetBody, snapshot.controlled.color, state.targetColor)
	}
	if !state.controlledInit {
		state.controlledType = snapshot.controlled.resourceType
		state.controlledInit = true
	} else if snapshot.controlled.resourceType != state.controlledType {
		return nil, fmt.Errorf("controlled resourcetype changed from %q to %q", state.controlledType, snapshot.controlled.resourceType)
	}
	expectedVersions := strictWorkingSorted(state.versions)
	if snapshot.history.root != state.versions[0] || !reflect.DeepEqual(snapshot.history.versions, expectedVersions) {
		return nil, fmt.Errorf("history root/version-set = %s/%v, want %s/%v", snapshot.history.root, snapshot.history.versions, state.versions[0], expectedVersions)
	}
	if !state.historyInit {
		state.historyColor = snapshot.history.color
		state.historyColorPresent = snapshot.history.colorPresent
		state.historyInit = true
	} else if snapshot.history.color != state.historyColor || snapshot.history.colorPresent != state.historyColorPresent {
		return nil, fmt.Errorf("history dead color changed from %q/%v to %q/%v", state.historyColor, state.historyColorPresent, snapshot.history.color, snapshot.history.colorPresent)
	}
	if len(snapshot.versions) != len(state.versions) {
		return nil, fmt.Errorf("version snapshot count = %d, want %d", len(snapshot.versions), len(state.versions))
	}
	strictWorkingResetCheckouts(state)
	names := map[string]string{}
	for path, actual := range snapshot.versions {
		if previous := names[actual.name]; previous != "" {
			return nil, fmt.Errorf("version-name %q is shared by %s and %s", actual.name, previous, path)
		}
		names[actual.name] = path
		if actual.history != state.history || !reflect.DeepEqual(strictWorkingSorted(actual.predecessors), strictWorkingSorted(state.predecessors[path])) || !reflect.DeepEqual(strictWorkingSorted(actual.successors), strictWorkingSorted(state.successors[path])) || !reflect.DeepEqual(strictWorkingSorted(actual.checkouts), strictWorkingSorted(state.checkouts[path])) || actual.body != state.bodies[path] || actual.color != state.colors[path] {
			return nil, fmt.Errorf("version %s baseline differs: history %s/%s predecessors %v/%v successors %v/%v checkouts %v/%v body %q/%q color %q/%q", path, actual.history, state.history, actual.predecessors, state.predecessors[path], actual.successors, state.successors[path], actual.checkouts, state.checkouts[path], actual.body, state.bodies[path], actual.color, state.colors[path])
		}
		if expected, ok := state.versionTypes[path]; ok {
			if actual.resourceType != expected {
				return nil, fmt.Errorf("version %s resourcetype = %q, want %q", path, actual.resourceType, expected)
			}
		} else {
			state.versionTypes[path] = actual.resourceType
		}
		if expected, ok := state.versionNames[path]; ok {
			if actual.name != expected {
				return nil, fmt.Errorf("version %s name changed from %q to %q", path, expected, actual.name)
			}
		} else {
			state.versionNames[path] = actual.name
		}
		if expected, ok := state.versionCheckoutFork[path]; ok {
			if actual.checkoutFork != expected {
				return nil, fmt.Errorf("version %s checkout-fork changed from %q to %q", path, expected, actual.checkoutFork)
			}
		} else {
			state.versionCheckoutFork[path] = actual.checkoutFork
		}
		if expected, ok := state.versionCheckinFork[path]; ok {
			if actual.checkinFork != expected {
				return nil, fmt.Errorf("version %s checkin-fork changed from %q to %q", path, expected, actual.checkinFork)
			}
		} else {
			state.versionCheckinFork[path] = actual.checkinFork
		}
	}
	active := 0
	for _, path := range state.workingOrder {
		if !state.working[path].deleted {
			active++
		}
	}
	if len(snapshot.working) != active {
		return nil, fmt.Errorf("working snapshot count = %d, want %d", len(snapshot.working), active)
	}
	for path, actual := range snapshot.working {
		expected := state.working[path]
		if actual.source != expected.source || !reflect.DeepEqual(strictWorkingSorted(actual.predecessors), strictWorkingSorted(expected.predecessors)) || actual.body != expected.body || actual.color != expected.color || actual.autoUpdatePresent != (expected.autoUpdate != "") || actual.autoUpdate != expected.autoUpdate {
			return nil, fmt.Errorf("working %s baseline differs: source %s/%s predecessors %v/%v body %q/%q color %q/%q auto-update %q/%q present %v/%v", path, actual.source, expected.source, actual.predecessors, expected.predecessors, actual.body, expected.body, actual.color, expected.color, actual.autoUpdate, expected.autoUpdate, actual.autoUpdatePresent, expected.autoUpdate != "")
		}
		if !expected.initialized {
			expected.resourceType = actual.resourceType
			expected.checkoutFork = actual.checkoutFork
			expected.checkinFork = actual.checkinFork
			expected.initialized = true
		} else if actual.resourceType != expected.resourceType || actual.checkoutFork != expected.checkoutFork || actual.checkinFork != expected.checkinFork {
			return nil, fmt.Errorf("working %s type/fork properties changed", path)
		}
	}
	return snapshot, nil
}
