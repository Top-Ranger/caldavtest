package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictPrivilegeDenialState struct {
	home             string
	homeBaseline     map[string]string
	identity         *strictACEvaluationIdentity
	secondPrincipal  string
	sentinel         string
	sentinelBody     []byte
	sentinelColor    string
	sentinelBaseline *strictACLRestrictionResource
	paths            []string
	roots            []string
	known            map[string]bool
	historyOrder     []string
	histories        map[string]bool
	versions         map[string]bool
	locks            []strictPrivilegeLock
	cleaned          bool
	cleanupAttempted bool
}

type strictPrivilegeLock struct {
	path  string
	token string
}

type strictPrivilegeResource struct {
	key          string
	path         string
	collection   bool
	body         []byte
	color        string
	baseline     *strictACLRestrictionResource
	current      *strictACLRestrictionResource
	controlNodes []*strictXMLNode
	probeNodes   []*strictXMLNode
}

type strictPrivilegeFixture struct {
	state         *strictPrivilegeDenialState
	profile       strictPrivilegeProfile
	name          string
	root          string
	paths         map[string]string
	resources     map[string]*strictPrivilegeResource
	absent        map[string]string
	secrets       []string
	versionSource string
	lockToken     string
}

func strictPrivilegeChild(parent, name string) string {
	return strings.TrimRight(parent, "/") + "/" + name
}

func strictPrivilegeSkipf(format string, args ...any) error {
	return strictACEvaluationSkipf(format, args...)
}

func strictPrivilegeIsSkip(err error) bool {
	return strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported)
}

func strictPrivilegeFail(t *harness.T, label string, err error) error {
	t.Errorf("%s: %v", label, err)
	return err
}

func (s *strictPrivilegeDenialState) addPath(path string) {
	if s.known[path] {
		return
	}
	s.known[path] = true
	s.paths = append(s.paths, path)
}

func (s *strictPrivilegeDenialState) addHistory(path string) {
	if path == "" || s.histories[path] {
		return
	}
	s.histories[path] = true
	s.historyOrder = append(s.historyOrder, path)
}

func (s *strictPrivilegeDenialState) addVersion(path string) {
	if path != "" {
		s.versions[path] = true
	}
}

func strictPrivilegeSecondIdentity(ctx context.Context, t *harness.T) (*strictACEvaluationIdentity, string, error) {
	if t.Client2 == nil {
		return nil, "", strictPrivilegeSkipf("second user is unavailable")
	}
	response, err := t.Client2.Do(ctx, client.Request{Method: "PROPFIND", Path: "/", Body: dav.PropfindBody(false, "<D:current-user-principal/>"), Headers: map[string]string{"Depth": "0"}, NoRedirect: true})
	if err != nil {
		return nil, "", err
	}
	target, err := strictACEvaluationResponse(t, t.Client2, response, "/", "19c.10 second-principal discovery")
	if err != nil {
		return nil, "", err
	}
	property, _, err := strictACEvaluationRequireProperty(target, davNamespace, "current-user-principal", http.StatusOK)
	if err != nil {
		return nil, "", err
	}
	hrefs := strictXMLHrefs(property)
	if len(hrefs) != 1 || len(property.Children) != 1 || strings.TrimSpace(hrefs[0]) == "" {
		return nil, "", fmt.Errorf("current-user-principal requires one nonempty href")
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
		resource, err := strictPrincipalMatchReadResource(ctx, t, t.Client2, key, "19c.10 identity "+key)
		if err != nil {
			return nil, "", err
		}
		resourceType := strictPrincipalMatchProperty(resource, "resourcetype")
		membership := strictPrincipalMatchProperty(resource, "group-membership")
		if !resource.principal || resourceType.code != http.StatusOK || resource.canonical == "" || membership.code != http.StatusOK {
			return nil, "", strictPrivilegeSkipf("second-user identity %s lacks principal resourcetype, principal-URL, or group-membership", key)
		}
		canonical := strictPrincipalMatchPath(resource.canonical)
		if identity.matches[canonical] {
			continue
		}
		identity.matches[canonical] = true
		if len(identity.matches) > 64 {
			return nil, "", strictPrivilegeSkipf("second-user transitive group closure exceeds 64 principals")
		}
		queue = append(queue, resource.memberships...)
	}
	if len(identity.matches) == 0 {
		return nil, "", strictPrivilegeSkipf("second-user identity is empty")
	}
	return identity, strictPrincipalMatchPath(principal), nil
}

func strictPrivilegeDenialNewState(ctx context.Context, t *harness.T) (*strictPrivilegeDenialState, error) {
	home := t.Feats.PlainHome
	if home == "" {
		home = davBase(t)
	}
	resolved, err := strictPrincipalSearchResolve(t.Client, home)
	if err != nil {
		return nil, err
	}
	home = strictPrincipalMatchPath(resolved)
	baseline, err := strictACEvaluationMembers(ctx, t, home, "19c.10 original home membership")
	if err != nil {
		return nil, err
	}
	identity, principal, err := strictPrivilegeSecondIdentity(ctx, t)
	if err != nil {
		return nil, err
	}
	state := &strictPrivilegeDenialState{
		home: home, homeBaseline: baseline, identity: identity, secondPrincipal: principal,
		known: map[string]bool{}, histories: map[string]bool{}, versions: map[string]bool{},
	}
	state.sentinel = strictPrivilegeChild(home, t.Fixtures.Path("privilege-denial-sentinel.txt"))
	state.sentinelBody = []byte("privilege-denial-original-sentinel")
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(state.sentinel, "/"), "text/plain; charset=utf-8", state.sentinelBody); err != nil {
		return nil, err
	}
	state.addPath(state.sentinel)
	state.sentinelColor = "original-privilege-sentinel"
	if !strictSetDeadProperty(ctx, t, state.sentinel, "color", state.sentinelColor) {
		return nil, fmt.Errorf("sentinel color setup failed: %w", fixtures.ErrUnsupported)
	}
	state.sentinelBaseline, err = strictACLRestrictionRead(ctx, t, state.sentinel, "19c.10 original sentinel")
	if err != nil {
		return nil, err
	}
	return state, nil
}

func strictPrivilegeNewFixture(ctx context.Context, t *harness.T, state *strictPrivilegeDenialState, profile strictPrivilegeProfile) (*strictPrivilegeFixture, error) {
	fixture := &strictPrivilegeFixture{
		state: state, profile: profile, name: profile.name,
		paths: map[string]string{}, resources: map[string]*strictPrivilegeResource{}, absent: map[string]string{},
	}
	fixture.root = strictPrivilegeChild(state.home, t.Fixtures.Path("privilege-denial-"+profile.name))
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(fixture.root, "/")); err != nil {
		return nil, err
	}
	state.addPath(fixture.root)
	state.roots = append(state.roots, fixture.root)
	fixture.paths["root"] = fixture.root
	fixture.resources["root"] = &strictPrivilegeResource{key: "root", path: fixture.root, collection: true}
	return fixture, nil
}

func strictPrivilegeAddCollection(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture, key, parent, name string) error {
	path := strictPrivilegeChild(fixture.paths[parent], name)
	if err := t.Fixtures.MKCOL(ctx, strings.TrimPrefix(path, "/")); err != nil {
		return err
	}
	fixture.state.addPath(path)
	fixture.paths[key] = path
	fixture.resources[key] = &strictPrivilegeResource{key: key, path: path, collection: true}
	return nil
}

func strictPrivilegeAddFile(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture, key, parent, name string) error {
	path := strictPrivilegeChild(fixture.paths[parent], name)
	body := []byte("private-" + fixture.name + "-" + key)
	if err := t.Fixtures.PUT(ctx, strings.TrimPrefix(path, "/"), "text/plain; charset=utf-8", body); err != nil {
		return err
	}
	fixture.state.addPath(path)
	color := "color-" + fixture.name + "-" + key
	if !strictSetDeadProperty(ctx, t, path, "color", color) {
		return fmt.Errorf("color setup failed for %s: %w", key, fixtures.ErrUnsupported)
	}
	fixture.paths[key] = path
	fixture.resources[key] = &strictPrivilegeResource{key: key, path: path, body: body, color: color}
	fixture.secrets = append(fixture.secrets, string(body), color)
	return nil
}

func strictPrivilegeAddAbsent(t *harness.T, fixture *strictPrivilegeFixture, key, parent, name string) {
	path := strictPrivilegeChild(fixture.paths[parent], name)
	fixture.paths[key] = path
	fixture.absent[key] = path
	fixture.state.addPath(path)
	t.Fixtures.Track(strings.TrimPrefix(path, "/"))
}

func strictPrivilegeOwnerVersionControl(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture, checkout bool) error {
	target := fixture.paths["target"]
	response, err := t.Fixtures.RequestNoRedirect(ctx, "VERSION-CONTROL", strings.TrimPrefix(target, "/"), nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.10 "+fixture.name+" owner VERSION-CONTROL", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictPrivilegeSkipf("owner VERSION-CONTROL returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusCreated {
		return fmt.Errorf("owner VERSION-CONTROL returned HTTP %d", response.Status)
	}
	if err := strictVersionLifecycleResponseBody(response, "version-control-response"); err != nil {
		return err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, target, "19c.10 "+fixture.name+" version baseline", "checked-in", "checked-out", "version-history")
	if err != nil {
		return err
	}
	current, err := strictVersionLifecycleHref(t.Client, resource, "checked-in")
	if err != nil {
		return err
	}
	history, err := strictVersionLifecycleHref(t.Client, resource, "version-history")
	if err != nil {
		return err
	}
	fixture.state.addHistory(history)
	fixture.state.addVersion(current)
	fixture.versionSource = current
	if !checkout {
		return nil
	}
	checkoutResponse, err := t.Fixtures.RequestNoRedirect(ctx, "CHECKOUT", strings.TrimPrefix(target, "/"), nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.10 "+fixture.name+" owner CHECKOUT", checkoutResponse)
	if checkoutResponse.Status == http.StatusForbidden || checkoutResponse.Status == http.StatusMethodNotAllowed || checkoutResponse.Status == http.StatusNotImplemented {
		return strictPrivilegeSkipf("owner CHECKOUT returned HTTP %d", checkoutResponse.Status)
	}
	if checkoutResponse.Status != http.StatusOK && checkoutResponse.Status != http.StatusNoContent {
		return fmt.Errorf("owner CHECKOUT returned HTTP %d", checkoutResponse.Status)
	}
	strictExpectNoCache(t, "19c.10 "+fixture.name+" owner CHECKOUT", checkoutResponse)
	if err := strictVersionLifecycleResponseBody(checkoutResponse, "checkout-response"); err != nil {
		return err
	}
	checkedOut, err := strictVersionLifecycleRead(ctx, t, target, "19c.10 "+fixture.name+" checked-out baseline", "checked-in", "checked-out", "version-history")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleAbsent(checkedOut, "checked-in"); err != nil {
		return err
	}
	current, err = strictVersionLifecycleHref(t.Client, checkedOut, "checked-out")
	if err != nil {
		return err
	}
	fixture.state.addVersion(current)
	fixture.versionSource = current
	return nil
}

func strictPrivilegeReportLinkProperty(fixture *strictPrivilegeFixture) []byte {
	return []byte(`<X:report-link xmlns:X="` + testNamespace + `" xmlns:D="DAV:"><D:href>` + xmlEsc(fixture.paths["referenced"]) + `</D:href><D:href>` + xmlEsc(fixture.paths["other"]) + `</D:href></X:report-link>`)
}

func strictPrivilegeSetupFixture(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture) error {
	switch fixture.profile.setup {
	case "target-file", "unlock":
		return strictPrivilegeAddFile(ctx, t, fixture, "target", "root", "target.txt")
	case "target-collection":
		return strictPrivilegeAddCollection(ctx, t, fixture, "target", "root", "target")
	case "new-target":
		strictPrivilegeAddAbsent(t, fixture, "new", "root", "new.txt")
		return nil
	case "copy-existing":
		if err := strictPrivilegeAddFile(ctx, t, fixture, "source", "root", "source.txt"); err != nil {
			return err
		}
		return strictPrivilegeAddFile(ctx, t, fixture, "destination", "root", "destination.txt")
	case "copy-new":
		if err := strictPrivilegeAddFile(ctx, t, fixture, "source", "root", "source.txt"); err != nil {
			return err
		}
		if err := strictPrivilegeAddCollection(ctx, t, fixture, "target-parent", "root", "target-parent"); err != nil {
			return err
		}
		strictPrivilegeAddAbsent(t, fixture, "destination", "target-parent", "destination.txt")
		return nil
	case "move-new", "move-existing", "delete":
		if err := strictPrivilegeAddCollection(ctx, t, fixture, "source-parent", "root", "source-parent"); err != nil {
			return err
		}
		if err := strictPrivilegeAddFile(ctx, t, fixture, "source", "source-parent", "source.txt"); err != nil {
			return err
		}
		if fixture.profile.setup == "delete" {
			return nil
		}
		if err := strictPrivilegeAddCollection(ctx, t, fixture, "target-parent", "root", "target-parent"); err != nil {
			return err
		}
		if fixture.profile.setup == "move-existing" {
			return strictPrivilegeAddFile(ctx, t, fixture, "destination", "target-parent", "destination.txt")
		}
		strictPrivilegeAddAbsent(t, fixture, "destination", "target-parent", "destination.txt")
		return nil
	case "checkout":
		if err := strictPrivilegeAddFile(ctx, t, fixture, "target", "root", "target.txt"); err != nil {
			return err
		}
		return strictPrivilegeOwnerVersionControl(ctx, t, fixture, false)
	case "checkin":
		if err := strictPrivilegeAddFile(ctx, t, fixture, "target", "root", "target.txt"); err != nil {
			return err
		}
		return strictPrivilegeOwnerVersionControl(ctx, t, fixture, true)
	case "merge":
		if err := strictPrivilegeAddFile(ctx, t, fixture, "target", "root", "target.txt"); err != nil {
			return err
		}
		return strictPrivilegeOwnerVersionControl(ctx, t, fixture, false)
	case "report":
		if err := strictPrivilegeAddFile(ctx, t, fixture, "referenced", "root", "referenced.txt"); err != nil {
			return err
		}
		if err := strictPrivilegeAddFile(ctx, t, fixture, "other", "root", "other.txt"); err != nil {
			return err
		}
		body := dav.PropPatchSetBody(string(strictPrivilegeReportLinkProperty(fixture)))
		response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", strings.TrimPrefix(fixture.root, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
		if err != nil {
			return err
		}
		strictNoteStatus(t, "19c.10 "+fixture.name+" report-link setup", response)
		if response.Status >= 400 && response.Status < 500 || response.Status == http.StatusNotImplemented {
			return strictPrivilegeSkipf("report-link setup returned HTTP %d", response.Status)
		}
		key := strictWrongStatePropertyKey{space: testNamespace, local: "report-link"}
		return strictWrongStatePatchSuccess(response, fixture.root, key, t.Client)
	default:
		return fmt.Errorf("unknown fixture setup %q", fixture.profile.setup)
	}
}

func strictPrivilegeReadBaselines(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture) error {
	keys := make([]string, 0, len(fixture.resources))
	for key := range fixture.resources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		resource := fixture.resources[key]
		baseline, err := strictACLRestrictionRead(ctx, t, resource.path, "19c.10 "+fixture.name+" "+key+" baseline")
		if err != nil {
			return err
		}
		resource.baseline = baseline
		resource.current = baseline
	}
	return nil
}

func strictPrivilegeRequirementMap(fixture *strictPrivilegeFixture) (map[string]map[strictACEvaluationKey]bool, map[string]map[strictACEvaluationKey]bool, map[string]map[strictACEvaluationKey]bool, error) {
	control := map[string]map[strictACEvaluationKey]bool{}
	method := map[string]map[strictACEvaluationKey]bool{}
	for key := range fixture.resources {
		control[key] = map[strictACEvaluationKey]bool{
			strictPrivilegeKey("read"): true, strictPrivilegeKey("read-acl"): true, strictPrivilegeKey("read-current-user-privilege-set"): true,
		}
		method[key] = map[strictACEvaluationKey]bool{}
	}
	for _, requirement := range fixture.profile.requirements {
		if fixture.resources[requirement.resource] == nil {
			return nil, nil, nil, fmt.Errorf("requirement references missing resource %s", requirement.resource)
		}
		if control[requirement.resource] == nil {
			control[requirement.resource] = map[strictACEvaluationKey]bool{}
			method[requirement.resource] = map[strictACEvaluationKey]bool{}
		}
		key := strictPrivilegeKey(requirement.privilege)
		control[requirement.resource][key] = true
		method[requirement.resource][key] = true
	}
	violations := map[string]map[strictACEvaluationKey]bool{}
	for _, violation := range fixture.profile.violations {
		if !method[violation.resource][strictPrivilegeKey(violation.privilege)] {
			return nil, nil, nil, fmt.Errorf("violation %s/%s is not a requirement", violation.resource, violation.privilege)
		}
		if violations[violation.resource] == nil {
			violations[violation.resource] = map[strictACEvaluationKey]bool{}
		}
		violations[violation.resource][strictPrivilegeKey(violation.privilege)] = true
	}
	return control, method, violations, nil
}

func strictPrivilegeSortedKeys(values map[strictACEvaluationKey]bool) []strictACEvaluationKey {
	keys := make([]strictACEvaluationKey, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].space != keys[j].space {
			return keys[i].space < keys[j].space
		}
		return keys[i].local < keys[j].local
	})
	return keys
}

func strictPrivilegeGrantCandidate(resource *strictACLRestrictionResource, required strictACEvaluationKey) (strictACEvaluationKey, error) {
	tree := resource.base.tree
	if entry := tree.nodes[required]; entry != nil && !entry.abstract {
		return required, nil
	}
	candidates := []strictACEvaluationKey{}
	for _, candidate := range tree.order {
		entry := tree.nodes[candidate]
		if !entry.abstract && entry.closure[required] {
			candidates = append(candidates, candidate)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return len(tree.nodes[candidates[i]].closure) < len(tree.nodes[candidates[j]].closure)
	})
	if len(candidates) == 0 {
		return strictACEvaluationKey{}, strictPrivilegeSkipf("DAV:%s has no grantable supported privilege on %s", required.local, resource.path)
	}
	return candidates[0], nil
}

func strictPrivilegeDenyCandidate(resource *strictACLRestrictionResource, required, violations map[strictACEvaluationKey]bool, violation strictACEvaluationKey) (strictACEvaluationKey, error) {
	tree := resource.base.tree
	candidates := []strictACEvaluationKey{}
	for _, candidate := range tree.order {
		entry := tree.nodes[candidate]
		if entry.abstract || !entry.closure[violation] {
			continue
		}
		isolated := true
		for other := range required {
			if !violations[other] && entry.closure[other] {
				isolated = false
				break
			}
		}
		if isolated {
			candidates = append(candidates, candidate)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i] == violation {
			return true
		}
		if candidates[j] == violation {
			return false
		}
		return len(tree.nodes[candidates[i]].closure) < len(tree.nodes[candidates[j]].closure)
	})
	if len(candidates) == 0 {
		return strictACEvaluationKey{}, strictPrivilegeSkipf("DAV:%s cannot be isolated on %s without denying another required privilege", violation.local, resource.path)
	}
	return candidates[0], nil
}

func strictPrivilegePlan(resource *strictPrivilegeResource, controlRequired, methodRequired, violations map[strictACEvaluationKey]bool) ([]strictACEvaluationKey, []strictACEvaluationKey, error) {
	grantSet := map[strictACEvaluationKey]bool{}
	for key := range controlRequired {
		candidate, err := strictPrivilegeGrantCandidate(resource.baseline, key)
		if err != nil {
			return nil, nil, err
		}
		grantSet[candidate] = true
	}
	denySet := map[strictACEvaluationKey]bool{}
	for key := range violations {
		candidate, err := strictPrivilegeDenyCandidate(resource.baseline, methodRequired, violations, key)
		if err != nil {
			return nil, nil, err
		}
		denySet[candidate] = true
	}
	return strictPrivilegeSortedKeys(grantSet), strictPrivilegeSortedKeys(denySet), nil
}

func strictPrivilegeApplyACL(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture, resource *strictPrivilegeResource, nodes []*strictXMLNode, label string) error {
	body, err := strictACLRestrictionRender(nodes)
	if err != nil {
		return err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "ACL", strings.TrimPrefix(resource.path, "/"), body, map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictPrivilegeSkipf("%s returned HTTP %d", label, response.Status)
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 200/204", label, response.Status)
	}
	current, err := strictACLRestrictionVerifyAccepted(ctx, t, resource.baseline, nodes, label+" read-back")
	if err != nil {
		return err
	}
	resource.current = current
	return nil
}

func strictPrivilegeVerifyEffective(t *harness.T, fixture *strictPrivilegeFixture, resource *strictPrivilegeResource, required, violations map[strictACEvaluationKey]bool, label string) error {
	for _, key := range strictPrivilegeSortedKeys(required) {
		granted, err := strictACEvaluationEvaluate(resource.current.base, fixture.state.identity, t.Client, map[strictACEvaluationKey]bool{key: true})
		if err != nil {
			return err
		}
		expected := !violations[key]
		if granted != expected {
			return strictPrivilegeSkipf("%s effective DAV:%s on %s = %v, want %v", label, key.local, resource.path, granted, expected)
		}
	}
	return nil
}

func strictPrivilegePrepareACL(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture) error {
	controlRequired, methodRequired, violations, err := strictPrivilegeRequirementMap(fixture)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(fixture.resources))
	for key := range fixture.resources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		resource := fixture.resources[key]
		grants, denies, err := strictPrivilegePlan(resource, controlRequired[key], methodRequired[key], violations[key])
		if err != nil {
			return err
		}
		baseline := strictACLRestrictionDirectNodes(resource.baseline)
		grant := strictACEvaluationMakeACE(fixture.state.secondPrincipal, true, grants)
		resource.controlNodes = append(append([]*strictXMLNode(nil), baseline...), grant)
		label := "19c.10 " + fixture.name + " " + key + " control ACL"
		if err := strictPrivilegeApplyACL(ctx, t, fixture, resource, resource.controlNodes, label); err != nil {
			return err
		}
		if err := strictPrivilegeVerifyEffective(t, fixture, resource, controlRequired[key], nil, label); err != nil {
			return err
		}
		probe := append([]*strictXMLNode(nil), baseline...)
		if len(denies) > 0 {
			probe = append(probe, strictACEvaluationMakeACE(fixture.state.secondPrincipal, false, denies))
		}
		probe = append(probe, grant)
		resource.probeNodes = probe
		probeLabel := "19c.10 " + fixture.name + " " + key + " probe ACL"
		if err := strictPrivilegeApplyACL(ctx, t, fixture, resource, probe, probeLabel); err != nil {
			return err
		}
		if err := strictPrivilegeVerifyEffective(t, fixture, resource, methodRequired[key], violations[key], probeLabel); err != nil {
			return err
		}
	}
	return nil
}
