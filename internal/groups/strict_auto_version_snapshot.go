package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

type strictAutoVersionResourceSnapshot struct {
	current      string
	checkedOut   bool
	history      string
	autoVersion  string
	body         string
	color        string
	resourceType string
	predecessors []string
	lockTokens   []string
	members      map[string]string
}

type strictAutoVersionVersionSnapshot struct {
	name           string
	history        string
	body           string
	color          string
	resourceType   string
	predecessors   []string
	successors     []string
	checkouts      []string
	bindings       map[string]string
	bindingPresent bool
}

type strictAutoVersionHistorySnapshot struct {
	root         string
	resourceType string
	color        string
	colorPresent bool
	versions     []string
}

type strictAutoVersionSnapshot struct {
	resource strictAutoVersionResourceSnapshot
	history  strictAutoVersionHistorySnapshot
	versions map[string]strictAutoVersionVersionSnapshot
}

type strictAutoVersionMode int

const (
	strictAutoVersionExistingCheckedIn strictAutoVersionMode = iota
	strictAutoVersionExistingCheckedOut
	strictAutoVersionNewCheckedIn
)

type strictAutoVersionExpectOptions struct {
	newPath     string
	body        string
	color       string
	autoVersion string
	mode        strictAutoVersionMode
	lockTokens  []string
	bindings    map[string]string
	members     []string
}

type strictAutoVersionExpectation struct {
	resource strictAutoVersionResourceSnapshot
	root     string
	versions map[string]strictAutoVersionVersionSnapshot
	members  []string
}

func strictAutoVersionLockTokens(node *strictXMLNode) []string {
	if node == nil {
		return nil
	}
	var tokens []string
	seen := map[string]bool{}
	for _, active := range strictXMLChildren(node, davNamespace, "activelock") {
		locktoken := strictXMLFirst(active, davNamespace, "locktoken")
		if locktoken == nil {
			continue
		}
		for _, href := range strictXMLChildren(locktoken, davNamespace, "href") {
			token := strings.TrimSpace(href.Text)
			if token != "" && !seen[token] {
				seen[token] = true
				tokens = append(tokens, token)
			}
		}
	}
	sort.Strings(tokens)
	return tokens
}

func strictAutoVersionValue(resource *strictVersionLifecycleResource) (string, error) {
	node, _, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "auto-version", http.StatusOK)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(node.Text) != "" || len(node.Children) > 1 {
		return "", fmt.Errorf("DAV:auto-version has an invalid shape")
	}
	if len(node.Children) == 0 {
		return "", nil
	}
	child := node.Children[0]
	if child.Name.Space != davNamespace || len(child.Children) != 0 || strings.TrimSpace(child.Text) != "" {
		return "", fmt.Errorf("DAV:auto-version has an invalid value")
	}
	switch child.Name.Local {
	case "checkout-checkin", "checkout-unlocked-checkin", "checkout", "locked-checkout":
		return child.Name.Local, nil
	default:
		return "", fmt.Errorf("DAV:auto-version contains unknown value %s", child.Name.Local)
	}
}

func strictAutoVersionBindings(cl *client.Client, resource *strictVersionLifecycleResource, collection bool) (map[string]string, bool, error) {
	node, status, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "version-controlled-binding-set", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, false, err
	}
	if !collection {
		if status != http.StatusNotFound {
			return nil, false, fmt.Errorf("non-collection version exposes DAV:version-controlled-binding-set")
		}
		return nil, false, nil
	}
	if status != http.StatusOK {
		return nil, false, fmt.Errorf("collection version omitted DAV:version-controlled-binding-set")
	}
	bindings := map[string]string{}
	for _, child := range node.Children {
		if child.Name.Space != davNamespace || child.Name.Local != "version-controlled-binding" || strings.TrimSpace(child.Text) != "" || len(child.Children) != 2 {
			return nil, false, fmt.Errorf("invalid DAV:version-controlled-binding shape")
		}
		nameNode := strictXMLFirst(child, davNamespace, "binding-name")
		historyNode := strictXMLFirst(child, davNamespace, "version-history")
		if nameNode == nil || historyNode == nil || len(nameNode.Children) != 0 || strings.TrimSpace(nameNode.Text) == "" || strings.Contains(nameNode.Text, "/") {
			return nil, false, fmt.Errorf("invalid DAV:binding-name")
		}
		name := nameNode.Text
		if _, exists := bindings[name]; exists {
			return nil, false, fmt.Errorf("duplicate DAV:binding-name %q", name)
		}
		hrefs := strictXMLHrefs(historyNode)
		if len(hrefs) != 1 || len(historyNode.Children) != 1 {
			return nil, false, fmt.Errorf("DAV:version-controlled-binding %q requires one history href", name)
		}
		history, err := strictVersionLifecyclePath(cl, resource.path, hrefs[0])
		if err != nil {
			return nil, false, err
		}
		bindings[name] = history
	}
	return bindings, true, nil
}

func strictAutoVersionCapture(ctx context.Context, t *harness.T, state *strictAutoVersionState, target, history string, collection bool, label string) (*strictAutoVersionSnapshot, error) {
	resource, err := strictVersionLifecycleRead(ctx, t, target, label+" resource", "checked-in", "checked-out", "predecessor-set", "version-history", "auto-version", "lockdiscovery")
	if err != nil {
		return nil, err
	}
	checkedInNode, checkedInStatus, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "checked-in", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	checkedOutNode, checkedOutStatus, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "checked-out", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if checkedInStatus == http.StatusOK && checkedOutStatus == http.StatusOK || checkedInStatus == http.StatusNotFound && checkedOutStatus == http.StatusNotFound {
		return nil, fmt.Errorf("%s checked-in/checked-out statuses = %d/%d, want exactly one present", label, checkedInStatus, checkedOutStatus)
	}
	snapshot := &strictAutoVersionSnapshot{versions: map[string]strictAutoVersionVersionSnapshot{}}
	snapshot.resource.checkedOut = checkedOutStatus == http.StatusOK
	if snapshot.resource.checkedOut {
		if len(checkedInNode.Children) != 0 {
			return nil, fmt.Errorf("%s absent checked-in property contains content", label)
		}
		snapshot.resource.current, err = strictVersionLifecycleHref(t.Client, resource, "checked-out")
	} else {
		if len(checkedOutNode.Children) != 0 {
			return nil, fmt.Errorf("%s absent checked-out property contains content", label)
		}
		snapshot.resource.current, err = strictVersionLifecycleHref(t.Client, resource, "checked-in")
	}
	if err != nil {
		return nil, err
	}
	snapshot.resource.history, err = strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return nil, err
	}
	if snapshot.resource.history != history {
		return nil, fmt.Errorf("%s version-history = %s, want %s", label, snapshot.resource.history, history)
	}
	snapshot.resource.autoVersion, err = strictAutoVersionValue(resource)
	if err != nil {
		return nil, err
	}
	predecessorNode, predecessorStatus, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "predecessor-set", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if snapshot.resource.checkedOut {
		if predecessorStatus != http.StatusOK {
			return nil, fmt.Errorf("%s checked-out resource omitted DAV:predecessor-set", label)
		}
		snapshot.resource.predecessors = strictXMLHrefs(predecessorNode)
		if len(snapshot.resource.predecessors) != 1 {
			return nil, fmt.Errorf("%s predecessor-set href count = %d, want one", label, len(snapshot.resource.predecessors))
		}
		predecessor, err := strictVersionLifecyclePath(t.Client, target, snapshot.resource.predecessors[0])
		if err != nil {
			return nil, err
		}
		snapshot.resource.predecessors[0] = predecessor
	} else if predecessorStatus != http.StatusNotFound {
		return nil, fmt.Errorf("%s checked-in resource unexpectedly exposes DAV:predecessor-set", label)
	}
	lockNode, _, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "lockdiscovery", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	snapshot.resource.lockTokens = strictAutoVersionLockTokens(lockNode)
	snapshot.resource.resourceType, err = strictVersionLifecycleResourceType(resource)
	if err != nil {
		return nil, err
	}
	snapshot.resource.color, err = strictVersionLifecycleColor(resource)
	if err != nil {
		return nil, err
	}
	if collection {
		snapshot.resource.members, err = strictACEvaluationMembers(ctx, t, target, label+" members")
		if err != nil {
			return nil, err
		}
	} else {
		response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: target, NoRedirect: true})
		if err != nil {
			return nil, err
		}
		strictNoteStatus(t, label+" resource GET", response)
		if response.Status != http.StatusOK {
			return nil, fmt.Errorf("%s resource GET returned HTTP %d, want 200", label, response.Status)
		}
		snapshot.resource.body = string(response.Body)
	}
	historySnapshot, versions, err := strictAutoVersionCaptureHistory(ctx, t, state, history, collection, label)
	if err != nil {
		return nil, err
	}
	snapshot.history = historySnapshot
	snapshot.versions = versions
	state.observeLocks(target, snapshot.resource.lockTokens)
	return snapshot, nil
}

func strictAutoVersionCaptureHistory(ctx context.Context, t *harness.T, state *strictAutoVersionState, history string, collection bool, label string) (strictAutoVersionHistorySnapshot, map[string]strictAutoVersionVersionSnapshot, error) {
	historySnapshot := strictAutoVersionHistorySnapshot{}
	versions := map[string]strictAutoVersionVersionSnapshot{}
	historyResource, err := strictVersionLifecycleRead(ctx, t, history, label+" history", "version-set", "root-version")
	if err != nil {
		return historySnapshot, nil, err
	}
	if err := strictVersionLifecycleHistoryType(historyResource); err != nil {
		return historySnapshot, nil, err
	}
	historySnapshot.root, err = strictVersionLifecycleHref(t.Client, historyResource, "root-version")
	if err != nil {
		return historySnapshot, nil, err
	}
	historySnapshot.versions, err = strictVersionLifecycleHrefs(t.Client, historyResource, "version-set")
	if err != nil {
		return historySnapshot, nil, err
	}
	historySnapshot.resourceType, err = strictVersionLifecycleResourceType(historyResource)
	if err != nil {
		return historySnapshot, nil, err
	}
	colorNode, colorStatus, err := strictVersionLifecycleRequireProperty(historyResource.target, testNamespace, "color", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return historySnapshot, nil, err
	}
	historySnapshot.colorPresent = colorStatus == http.StatusOK
	if historySnapshot.colorPresent {
		if len(colorNode.Children) != 0 {
			return historySnapshot, nil, fmt.Errorf("%s history color contains child elements", label)
		}
		historySnapshot.color = colorNode.Text
	}
	for _, path := range historySnapshot.versions {
		versionResource, err := strictVersionLifecycleRead(ctx, t, path, label+" version "+path, "version-name", "predecessor-set", "successor-set", "checkout-set", "version-history", "version-controlled-binding-set")
		if err != nil {
			return historySnapshot, nil, err
		}
		version := strictAutoVersionVersionSnapshot{}
		version.name, err = strictVersionLifecycleName(versionResource)
		if err != nil {
			return historySnapshot, nil, err
		}
		version.history, err = strictVersionLifecycleHref(t.Client, versionResource, "version-history")
		if err != nil {
			return historySnapshot, nil, err
		}
		if version.history != history {
			return historySnapshot, nil, fmt.Errorf("%s version %s history = %s, want %s", label, path, version.history, history)
		}
		version.predecessors, err = strictVersionLifecycleHrefs(t.Client, versionResource, "predecessor-set")
		if err != nil {
			return historySnapshot, nil, err
		}
		version.successors, err = strictVersionLifecycleHrefs(t.Client, versionResource, "successor-set")
		if err != nil {
			return historySnapshot, nil, err
		}
		version.checkouts, err = strictVersionLifecycleHrefs(t.Client, versionResource, "checkout-set")
		if err != nil {
			return historySnapshot, nil, err
		}
		version.resourceType, err = strictVersionLifecycleResourceType(versionResource)
		if err != nil {
			return historySnapshot, nil, err
		}
		version.color, err = strictVersionLifecycleColor(versionResource)
		if err != nil {
			return historySnapshot, nil, err
		}
		version.bindings, version.bindingPresent, err = strictAutoVersionBindings(t.Client, versionResource, collection)
		if err != nil {
			return historySnapshot, nil, err
		}
		if !collection {
			response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
			if err != nil {
				return historySnapshot, nil, err
			}
			strictNoteStatus(t, label+" version GET "+path, response)
			if response.Status != http.StatusOK {
				return historySnapshot, nil, fmt.Errorf("%s version GET %s returned HTTP %d, want 200", label, path, response.Status)
			}
			version.body = string(response.Body)
		}
		versions[path] = version
		state.addVersion(path)
	}
	return historySnapshot, versions, nil
}

func strictAutoVersionCloneVersion(version strictAutoVersionVersionSnapshot) strictAutoVersionVersionSnapshot {
	version.predecessors = append([]string{}, version.predecessors...)
	version.successors = append([]string{}, version.successors...)
	version.checkouts = append([]string{}, version.checkouts...)
	if version.bindings != nil {
		bindings := map[string]string{}
		for name, history := range version.bindings {
			bindings[name] = history
		}
		version.bindings = bindings
	}
	return version
}

func strictAutoVersionLinearExpectation(vc *strictAutoVersionVC, options strictAutoVersionExpectOptions) strictAutoVersionExpectation {
	old := strictAutoVersionCloneVersion(vc.oldVersion)
	expectation := strictAutoVersionExpectation{root: vc.old, versions: map[string]strictAutoVersionVersionSnapshot{}, members: options.members}
	expectation.resource = strictAutoVersionResourceSnapshot{
		current: vc.old, history: vc.history, autoVersion: options.autoVersion, body: options.body,
		color: options.color, resourceType: vc.targetType, lockTokens: append([]string{}, options.lockTokens...),
	}
	switch options.mode {
	case strictAutoVersionExistingCheckedIn:
		old.successors = []string{}
		old.checkouts = []string{}
		expectation.versions[vc.old] = old
	case strictAutoVersionExistingCheckedOut:
		expectation.resource.checkedOut = true
		expectation.resource.predecessors = []string{vc.old}
		old.successors = []string{}
		old.checkouts = []string{vc.target}
		expectation.versions[vc.old] = old
	case strictAutoVersionNewCheckedIn:
		expectation.resource.current = options.newPath
		old.successors = []string{options.newPath}
		old.checkouts = []string{}
		expectation.versions[vc.old] = old
		expectation.versions[options.newPath] = strictAutoVersionVersionSnapshot{
			history: vc.history, body: options.body, color: options.color, resourceType: vc.targetType,
			predecessors: []string{vc.old}, successors: []string{}, checkouts: []string{},
			bindings: options.bindings, bindingPresent: vc.collection,
		}
	}
	return expectation
}

func strictAutoVersionSorted(values []string) []string {
	result := append([]string{}, values...)
	sort.Strings(result)
	return result
}

func strictAutoVersionCompare(actual *strictAutoVersionSnapshot, expected strictAutoVersionExpectation) error {
	left := actual.resource
	right := expected.resource
	if left.current != right.current || left.checkedOut != right.checkedOut || left.history != right.history || left.autoVersion != right.autoVersion || left.body != right.body || left.color != right.color || left.resourceType != right.resourceType {
		return fmt.Errorf("resource baseline = current %s/%s checked-out %v/%v history %s/%s auto %q/%q body %q/%q color %q/%q type %q/%q", left.current, right.current, left.checkedOut, right.checkedOut, left.history, right.history, left.autoVersion, right.autoVersion, left.body, right.body, left.color, right.color, left.resourceType, right.resourceType)
	}
	if !reflect.DeepEqual(strictAutoVersionSorted(left.predecessors), strictAutoVersionSorted(right.predecessors)) || !reflect.DeepEqual(strictAutoVersionSorted(left.lockTokens), strictAutoVersionSorted(right.lockTokens)) {
		return fmt.Errorf("resource predecessors/locks = %v/%v %v/%v, want %v/%v %v/%v", left.predecessors, right.predecessors, left.lockTokens, right.lockTokens, right.predecessors, right.predecessors, right.lockTokens, right.lockTokens)
	}
	if actual.history.root != expected.root {
		return fmt.Errorf("history root = %s, want %s", actual.history.root, expected.root)
	}
	expectedPaths := make([]string, 0, len(expected.versions))
	for path := range expected.versions {
		expectedPaths = append(expectedPaths, path)
	}
	sort.Strings(expectedPaths)
	if !reflect.DeepEqual(actual.history.versions, expectedPaths) || len(actual.versions) != len(expected.versions) {
		return fmt.Errorf("history versions = %v, want %v", actual.history.versions, expectedPaths)
	}
	names := map[string]string{}
	for path, want := range expected.versions {
		got, ok := actual.versions[path]
		if !ok {
			return fmt.Errorf("version %s is missing", path)
		}
		if want.name != "" && got.name != want.name {
			return fmt.Errorf("version %s name = %q, want %q", path, got.name, want.name)
		}
		if previous := names[got.name]; previous != "" {
			return fmt.Errorf("version-name %q is shared by %s and %s", got.name, previous, path)
		}
		names[got.name] = path
		if got.history != want.history || got.body != want.body || got.color != want.color || got.resourceType != want.resourceType || got.bindingPresent != want.bindingPresent || !reflect.DeepEqual(strictAutoVersionSorted(got.predecessors), strictAutoVersionSorted(want.predecessors)) || !reflect.DeepEqual(strictAutoVersionSorted(got.successors), strictAutoVersionSorted(want.successors)) || !reflect.DeepEqual(strictAutoVersionSorted(got.checkouts), strictAutoVersionSorted(want.checkouts)) || !reflect.DeepEqual(got.bindings, want.bindings) {
			return fmt.Errorf("version %s baseline differs: history %s/%s body %q/%q color %q/%q type %q/%q predecessors %v/%v successors %v/%v checkouts %v/%v bindings %v/%v present %v/%v", path, got.history, want.history, got.body, want.body, got.color, want.color, got.resourceType, want.resourceType, got.predecessors, want.predecessors, got.successors, want.successors, got.checkouts, want.checkouts, got.bindings, want.bindings, got.bindingPresent, want.bindingPresent)
		}
	}
	if expected.members != nil {
		paths := make([]string, 0, len(actual.resource.members))
		for path := range actual.resource.members {
			paths = append(paths, path)
		}
		want := append([]string{}, expected.members...)
		sort.Strings(paths)
		sort.Strings(want)
		if !reflect.DeepEqual(paths, want) {
			return fmt.Errorf("collection members = %v, want %v", paths, want)
		}
	}
	return nil
}

func strictAutoVersionExpectSnapshot(ctx context.Context, t *harness.T, state *strictAutoVersionState, vc *strictAutoVersionVC, expected strictAutoVersionExpectation, label string) error {
	actual, err := strictAutoVersionCapture(ctx, t, state, vc.target, vc.history, vc.collection, label)
	if err != nil {
		return err
	}
	if err := strictAutoVersionCompare(actual, expected); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return nil
}

func strictAutoVersionExpectLinear(ctx context.Context, t *harness.T, state *strictAutoVersionState, vc *strictAutoVersionVC, options strictAutoVersionExpectOptions, label string) error {
	return strictAutoVersionExpectSnapshot(ctx, t, state, vc, strictAutoVersionLinearExpectation(vc, options), label)
}
