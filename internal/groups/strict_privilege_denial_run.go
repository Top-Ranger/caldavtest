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
	"caldavtest/internal/harness"
)

type strictPrivilegeSnapshot struct {
	acl        *strictACLRestrictionResource
	bodyStatus int
	body       []byte
	members    map[string]string
	properties map[string]string
}

type strictPrivilegeFixtureSnapshot struct {
	resources map[string]strictPrivilegeSnapshot
	absent    map[string]int
}

var strictPrivilegeSnapshotDAVProperties = []string{
	"resourcetype", "lockdiscovery", "checked-in", "checked-out", "version-history",
	"version-controlled-configuration", "workspace", "activity", "supported-report-set", "merge-set", "auto-merge-set",
}

func strictPrivilegeCaptureResource(ctx context.Context, t *harness.T, resource *strictPrivilegeResource, baseline bool, label string) (strictPrivilegeSnapshot, error) {
	acl, err := strictACLRestrictionRead(ctx, t, resource.path, label+" ACL")
	if err != nil {
		return strictPrivilegeSnapshot{}, err
	}
	requested := []string{`<X:color xmlns:X="` + testNamespace + `"/>`, `<X:report-link xmlns:X="` + testNamespace + `"/>`}
	for _, local := range strictPrivilegeSnapshotDAVProperties {
		requested = append(requested, "<D:"+local+"/>")
	}
	response, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: resource.path, Body: dav.PropfindBody(false, requested...), Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return strictPrivilegeSnapshot{}, err
	}
	target, err := strictACEvaluationResponse(t, t.Client, response, resource.path, label+" properties")
	if err != nil {
		return strictPrivilegeSnapshot{}, err
	}
	result := strictPrivilegeSnapshot{acl: acl, properties: map[string]string{}}
	for _, key := range []strictWrongStatePropertyKey{{space: testNamespace, local: "color"}, {space: testNamespace, local: "report-link"}} {
		node, status, err := strictACEvaluationRequireProperty(target, key.space, key.local, http.StatusOK, http.StatusNotFound)
		if err != nil {
			return strictPrivilegeSnapshot{}, err
		}
		if status == http.StatusOK {
			value, err := strictWrongStateCanonical(t.Client, resource.path, node)
			if err != nil {
				return strictPrivilegeSnapshot{}, err
			}
			result.properties[key.space+" "+key.local] = value
		} else {
			result.properties[key.space+" "+key.local] = "404"
		}
	}
	for _, local := range strictPrivilegeSnapshotDAVProperties {
		node, status, err := strictACEvaluationRequireProperty(target, davNamespace, local, http.StatusOK, http.StatusNotFound)
		if err != nil {
			return strictPrivilegeSnapshot{}, err
		}
		key := davNamespace + " " + local
		if status == http.StatusNotFound {
			result.properties[key] = "404"
			continue
		}
		value, err := strictWrongStateCanonical(t.Client, resource.path, node)
		if err != nil {
			return strictPrivilegeSnapshot{}, err
		}
		result.properties[key] = value
	}
	if !resource.collection {
		get, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: resource.path, NoRedirect: true})
		if err != nil {
			return strictPrivilegeSnapshot{}, err
		}
		strictNoteStatus(t, label+" GET", get)
		if baseline && get.Status != http.StatusOK {
			return strictPrivilegeSnapshot{}, fmt.Errorf("baseline GET returned HTTP %d, want 200", get.Status)
		}
		result.bodyStatus = get.Status
		result.body = append([]byte(nil), get.Body...)
	}
	if resource.collection {
		members, err := strictACEvaluationMembers(ctx, t, resource.path, label+" members")
		if err != nil {
			return strictPrivilegeSnapshot{}, err
		}
		result.members = members
	}
	return result, nil
}

func strictPrivilegeCaptureFixture(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture, baseline bool, label string) (strictPrivilegeFixtureSnapshot, error) {
	result := strictPrivilegeFixtureSnapshot{resources: map[string]strictPrivilegeSnapshot{}, absent: map[string]int{}}
	keys := make([]string, 0, len(fixture.resources))
	for key := range fixture.resources {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		resource, err := strictPrivilegeCaptureResource(ctx, t, fixture.resources[key], baseline, label+" "+key)
		if err != nil {
			return strictPrivilegeFixtureSnapshot{}, err
		}
		result.resources[key] = resource
	}
	absent := make([]string, 0, len(fixture.absent))
	for key := range fixture.absent {
		absent = append(absent, key)
	}
	sort.Strings(absent)
	for _, key := range absent {
		response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: fixture.absent[key], NoRedirect: true})
		if err != nil {
			return strictPrivilegeFixtureSnapshot{}, err
		}
		strictNoteStatus(t, label+" absent "+key, response)
		if baseline && response.Status != http.StatusNotFound {
			return strictPrivilegeFixtureSnapshot{}, fmt.Errorf("absent %s returned HTTP %d, want 404", key, response.Status)
		}
		result.absent[key] = response.Status
	}
	return result, nil
}

func strictPrivilegeCompareSnapshots(before, after strictPrivilegeFixtureSnapshot, cl *client.Client) error {
	if len(before.resources) != len(after.resources) || !reflect.DeepEqual(before.absent, after.absent) {
		return fmt.Errorf("snapshot resource or absence sets changed")
	}
	for key, left := range before.resources {
		right, ok := after.resources[key]
		if !ok {
			return fmt.Errorf("snapshot resource %s disappeared", key)
		}
		equal, err := strictACLRestrictionEqual(left.acl, right.acl, cl)
		if err != nil {
			return err
		}
		if !equal || left.bodyStatus != right.bodyStatus || !reflect.DeepEqual(left.body, right.body) || !reflect.DeepEqual(left.members, right.members) || !reflect.DeepEqual(left.properties, right.properties) {
			return fmt.Errorf("snapshot resource %s changed", key)
		}
	}
	return nil
}

func strictPrivilegeVerifySentinel(ctx context.Context, t *harness.T, state *strictPrivilegeDenialState) error {
	current, err := strictACLRestrictionRead(ctx, t, state.sentinel, "19c.10 final sentinel ACL")
	if err != nil {
		return err
	}
	equal, err := strictACLRestrictionEqual(state.sentinelBaseline, current, t.Client)
	if err != nil {
		return err
	}
	if !equal {
		return fmt.Errorf("original sentinel ACL changed")
	}
	if err := strictACEvaluationExpectGET(ctx, t, state.sentinel, state.sentinelBody, true, "19c.10 final sentinel"); err != nil {
		return err
	}
	resource, err := strictVersionLifecycleRead(ctx, t, state.sentinel, "19c.10 final sentinel color", "color")
	if err != nil {
		return err
	}
	color, err := strictVersionLifecycleColor(resource)
	if err != nil {
		return err
	}
	if color != state.sentinelColor {
		return fmt.Errorf("original sentinel color = %q, want %q", color, state.sentinelColor)
	}
	return nil
}

func strictPrivilegeOptionsBody(kind string) []byte {
	if kind == "" {
		return nil
	}
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:options xmlns:D="DAV:"><D:` + kind + `-collection-set/></D:options>`)
}

func strictPrivilegePreflight(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture) error {
	path := fixture.paths[fixture.profile.path]
	response, err := t.Client.Do(ctx, client.Request{Method: "OPTIONS", Path: path, Body: strictPrivilegeOptionsBody(fixture.profile.optionsBody), Headers: map[string]string{"Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.10 "+fixture.name+" preflight OPTIONS", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictPrivilegeSkipf("preflight OPTIONS returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK {
		return fmt.Errorf("preflight OPTIONS returned HTTP %d, want 200", response.Status)
	}
	tokens := davTokens(response.Headers)
	for _, token := range fixture.profile.tokens {
		if !hasToken(tokens, token) {
			return strictPrivilegeSkipf("preflight OPTIONS omits DAV:%s", token)
		}
	}
	if fixture.profile.optionsBody != "" {
		root, err := strictParseXML(response.Body)
		if err != nil {
			return fmt.Errorf("malformed OPTIONS response: %v", err)
		}
		if root == nil || root.Name.Space != davNamespace || root.Name.Local != "options-response" {
			return fmt.Errorf("OPTIONS response root is not DAV:options-response")
		}
		local := fixture.profile.optionsBody + "-collection-set"
		sets := strictXMLChildren(root, davNamespace, local)
		if len(sets) != 1 {
			return strictPrivilegeSkipf("OPTIONS omitted DAV:%s", local)
		}
		base, err := strictVersionLifecycleOptionsBase(t, response, path)
		if err != nil {
			return err
		}
		prefixes := []string{}
		for _, child := range sets[0].Children {
			if child.Name.Space != davNamespace || child.Name.Local != "href" {
				continue
			}
			resolved, sameOrigin, err := strictVersionLifecycleResolve(t.Client, base, child.Text)
			if err != nil {
				return err
			}
			if sameOrigin {
				prefixes = append(prefixes, strictPrincipalMatchPath(resolved.EscapedPath()))
			}
		}
		if !strictVersionLifecyclePrefixMatch(fixture.paths["new"], prefixes) {
			return strictPrivilegeSkipf("generated target is outside advertised DAV:%s locations", local)
		}
	}
	if fixture.profile.report {
		reportResponse, err := t.Client.Do(ctx, client.Request{Method: "PROPFIND", Path: path, Body: dav.PropfindBody(false, "<D:supported-report-set/>"), Headers: map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}, NoRedirect: true})
		if err != nil {
			return err
		}
		target, err := strictACEvaluationResponse(t, t.Client, reportResponse, path, "19c.10 "+fixture.name+" supported reports")
		if err != nil {
			return err
		}
		supported, status, err := strictACEvaluationRequireProperty(target, davNamespace, "supported-report-set", http.StatusOK, http.StatusNotFound)
		if err != nil {
			return err
		}
		if status != http.StatusOK || strictXMLDescendant(supported, davNamespace, "expand-property") == nil {
			return strictPrivilegeSkipf("DAV:expand-property REPORT is not advertised")
		}
	}
	return nil
}

func strictPrivilegeOwnerLock(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture) error {
	if fixture.profile.setup != "unlock" {
		return nil
	}
	path := fixture.paths["target"]
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", strings.TrimPrefix(path, "/"), strictClass2LockBody("exclusive", ""), map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.10 "+fixture.name+" owner LOCK", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictPrivilegeSkipf("owner LOCK returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK {
		return fmt.Errorf("owner LOCK returned HTTP %d, want 200", response.Status)
	}
	actives, ok := strictClass2ResponseActives(t, "19c.10 "+fixture.name+" owner LOCK", response)
	if !ok || len(actives) != 1 {
		return fmt.Errorf("owner LOCK returned an invalid activelock")
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	if token == "" {
		token = actives[0].token
	}
	if token == "" || actives[0].token != token || !actives[0].write || actives[0].scope != "exclusive" || actives[0].depth != "0" || !strictClass2TokenURI(token) {
		return fmt.Errorf("owner LOCK returned mismatched lock token or activelock")
	}
	fixture.lockToken = token
	fixture.state.locks = append(fixture.state.locks, strictPrivilegeLock{path: path, token: token})
	return nil
}

func strictPrivilegeDestination(t *harness.T, path string) (string, error) {
	base, err := strictVersionLifecycleResourceBase(t.Client2, path)
	if err != nil {
		return "", err
	}
	if base.Scheme != "http" && base.Scheme != "https" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return "", fmt.Errorf("unsafe Destination URL %s", base.String())
	}
	return base.String(), nil
}

func strictPrivilegeProbeRequest(t *harness.T, fixture *strictPrivilegeFixture) client.Request {
	profile := fixture.profile
	body := strictPrivilegeRequestBody(profile, fixture)
	headers := map[string]string{}
	if body != nil {
		headers["Content-Type"] = "application/xml; charset=utf-8"
	}
	if profile.bodyKind == "put" {
		headers["Content-Type"] = "text/plain; charset=utf-8"
	}
	if profile.method == "PROPFIND" || profile.method == "REPORT" || profile.method == "COPY" || profile.method == "LOCK" {
		headers["Depth"] = "0"
	}
	if profile.method == "MOVE" {
		headers["Depth"] = "infinity"
	}
	if profile.destination != "" {
		destination, err := strictPrivilegeDestination(t, fixture.paths[profile.destination])
		if err != nil {
			headers["Destination"] = "invalid"
		} else {
			headers["Destination"] = destination
		}
		headers["Overwrite"] = "F"
		if profile.setup == "copy-existing" || profile.setup == "move-existing" {
			headers["Overwrite"] = "T"
		}
	}
	if profile.method == "UNLOCK" {
		headers["Lock-Token"] = "<" + fixture.lockToken + ">"
	}
	return client.Request{Method: profile.method, Path: fixture.paths[profile.path], Body: body, Headers: headers, NoRedirect: true}
}

func strictPrivilegeTrackResponseLock(fixture *strictPrivilegeFixture, response *client.Response) {
	if fixture.profile.method != "LOCK" || response == nil || response.Status < 200 || response.Status >= 300 {
		return
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	if token == "" {
		token = dav.LockToken(response.Body)
	}
	if token == "" {
		return
	}
	path := fixture.paths[fixture.profile.path]
	for _, lock := range fixture.state.locks {
		if lock.path == path && lock.token == token {
			return
		}
	}
	fixture.state.locks = append(fixture.state.locks, strictPrivilegeLock{path: path, token: token})
}

func strictPrivilegeAllowedPairs(fixture *strictPrivilegeFixture) map[string]bool {
	allowed := map[string]bool{}
	for _, violation := range fixture.profile.violations {
		key := strictPrivilegeKey(violation.privilege)
		allowed[strictPrivilegePair(strictPrincipalMatchPath(fixture.paths[violation.resource]), key.space, key.local)] = true
	}
	return allowed
}

func strictPrivilegeRunProbe(ctx context.Context, t *harness.T, fixture *strictPrivilegeFixture) error {
	label := "19c.10 " + fixture.name + " " + fixture.profile.method
	before, err := strictPrivilegeCaptureFixture(ctx, t, fixture, true, label+" before")
	if err != nil {
		return err
	}
	request := strictPrivilegeProbeRequest(t, fixture)
	if request.Headers["Destination"] == "invalid" {
		return fmt.Errorf("could not construct Destination")
	}
	response, requestErr := t.Client2.Do(ctx, request)
	strictPrivilegeTrackResponseLock(fixture, response)
	if response != nil {
		strictNoteStatus(t, label, response)
	}
	after, afterErr := strictPrivilegeCaptureFixture(ctx, t, fixture, false, label+" after")
	if afterErr != nil {
		if requestErr == nil && response != nil && response.Status != http.StatusForbidden && response.Status != http.StatusNotFound && strictPrivilegeIsSkip(afterErr) {
			return fmt.Errorf("%s returned HTTP %d; after-probe verification failed: %v", label, response.Status, afterErr)
		}
		return afterErr
	}
	if err := strictPrivilegeCompareSnapshots(before, after, t.Client); err != nil {
		return err
	}
	if requestErr != nil {
		return requestErr
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		if err := strictPrivilegeLeak(response, fixture.secrets); err != nil {
			return err
		}
		return strictPrivilegeSkipf("method returned HTTP %d and left state unchanged", response.Status)
	}
	if err := strictPrivilegeDenialError(response, t.Client2, strictPrivilegeAllowedPairs(fixture), fixture.secrets); err != nil {
		return err
	}
	if response.Status == http.StatusNotFound {
		t.Notef("%s: server hid the protected resource with 404", label)
	}
	return nil
}

func strictPrivilegeProfileError(t *harness.T, label string, err error) error {
	var transport *url.Error
	if strictPrivilegeIsSkip(err) || errors.As(err, &transport) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return strictPrivilegeFail(t, label, err)
}

func strictPrivilegeRunProfile(ctx context.Context, t *harness.T, state *strictPrivilegeDenialState, profile strictPrivilegeProfile) (completed bool, result error) {
	defer func() {
		if strictPrivilegeIsSkip(result) {
			t.Notef("reduced coverage: %s: %v", profile.name, result)
			completed = false
			result = nil
			return
		}
		if result != nil {
			completed = false
			result = strictPrivilegeProfileError(t, "19c.10 "+profile.name, result)
			return
		}
		if completed {
			t.Notef("19c.10 completed %s", profile.name)
		}
	}()
	fixture, err := strictPrivilegeNewFixture(ctx, t, state, profile)
	if err != nil {
		return false, err
	}
	if err := strictPrivilegeSetupFixture(ctx, t, fixture); err != nil {
		return false, err
	}
	if err := strictPrivilegePreflight(ctx, t, fixture); err != nil {
		return false, err
	}
	if err := strictPrivilegeReadBaselines(ctx, t, fixture); err != nil {
		return false, err
	}
	if err := strictPrivilegePrepareACL(ctx, t, fixture); err != nil {
		return false, err
	}
	if err := strictPrivilegeOwnerLock(ctx, t, fixture); err != nil {
		return false, err
	}
	if err := strictPrivilegeRunProbe(ctx, t, fixture); err != nil {
		return false, err
	}
	return true, nil
}

func strictPrivilegeCleanupLocks(ctx context.Context, t *harness.T, state *strictPrivilegeDenialState, label string) error {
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

func strictPrivilegeDiscoverHistories(ctx context.Context, t *harness.T, state *strictPrivilegeDenialState) {
	properties := []string{"checked-in", "checked-out", "version-history", "version-controlled-configuration"}
	for _, path := range state.paths {
		resource, err := strictVersionLifecycleRead(ctx, t, path, "19c.10 cleanup link discovery", properties...)
		if err != nil {
			continue
		}
		for _, local := range properties {
			hrefs, err := strictVersionLifecycleHrefs(t.Client, resource, local)
			if err != nil {
				continue
			}
			for _, href := range hrefs {
				switch local {
				case "checked-in", "checked-out":
					state.addVersion(href)
				default:
					state.addHistory(href)
				}
			}
		}
	}
	for index := 0; index < len(state.historyOrder) && index < 128; index++ {
		history := state.historyOrder[index]
		resource, err := strictVersionLifecycleRead(ctx, t, history, "19c.10 cleanup history discovery", "version-history", "version-set")
		if err != nil {
			continue
		}
		if hrefs, err := strictVersionLifecycleHrefs(t.Client, resource, "version-history"); err == nil {
			for _, href := range hrefs {
				state.addHistory(href)
			}
		}
		if hrefs, err := strictVersionLifecycleHrefs(t.Client, resource, "version-set"); err == nil {
			for _, href := range hrefs {
				state.addVersion(href)
			}
		}
	}
}

func strictPrivilegeCleanup(ctx context.Context, t *harness.T, state *strictPrivilegeDenialState, label string) error {
	state.cleanupAttempted = true
	var first error
	if err := strictPrivilegeCleanupLocks(ctx, t, state, label); err != nil {
		first = err
	}
	strictPrivilegeDiscoverHistories(ctx, t, state)
	roots := map[string]bool{}
	for _, root := range state.roots {
		roots[root] = true
	}
	for index := len(state.roots) - 1; index >= 0; index-- {
		if err := strictSharingDeleteVerified(ctx, t.Client, state.roots[index], label+" root "+state.roots[index]); err != nil && first == nil {
			first = err
		}
	}
	for index := len(state.paths) - 1; index >= 0; index-- {
		path := state.paths[index]
		if roots[path] {
			continue
		}
		if err := strictSharingDeleteVerified(ctx, t.Client, path, label+" "+path); err != nil && first == nil {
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
		first = fmt.Errorf("original home membership differs after cleanup")
	}
	if first != nil {
		return first
	}
	state.cleaned = true
	return nil
}

func strictPrivilegeDenialRunCase(ctx context.Context, t *harness.T) error {
	return strictPrivilegeDenialRunProfiles(ctx, t, strictPrivilegeDenialProfiles)
}

func strictPrivilegeDenialRunProfiles(ctx context.Context, t *harness.T, profiles []strictPrivilegeProfile) (result error) {
	defer func() {
		if strictACEvaluationIsSkip(result) {
			result = harness.NotApplicablef("19c.10 %v", result)
		}
	}()
	state, err := strictPrivilegeDenialNewState(ctx, t)
	if err != nil {
		return err
	}
	defer func() {
		if state.cleaned || state.cleanupAttempted {
			return
		}
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := strictPrivilegeCleanup(cleanupCtx, t, state, "19c.10 deferred cleanup"); err != nil {
			t.Errorf("19c.10 deferred cleanup: %v", err)
		}
	}()
	applicable := 0
	for _, profile := range profiles {
		completed, err := strictPrivilegeRunProfile(ctx, t, state, profile)
		if err != nil {
			return err
		}
		if completed {
			applicable++
		}
	}
	if applicable == 0 {
		return strictPrivilegeSkipf("no method privilege-denial profile was applicable")
	}
	if err := strictPrivilegeVerifySentinel(ctx, t, state); err != nil {
		return err
	}
	if err := strictPrivilegeCleanup(ctx, t, state, "19c.10 explicit cleanup"); err != nil {
		return err
	}
	t.Notef("19c.10 completed %d applicable method privilege-denial profiles; generated fixtures, locks, histories, and versions were cleaned", applicable)
	return nil
}
