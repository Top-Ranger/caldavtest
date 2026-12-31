package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/harness"
)

func strictACLLifecycleCreateSource(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture) error {
	if fixture.profile.collection {
		if err := strictACLLifecycleAddCollection(ctx, t, fixture, "source", "root", "source"); err != nil {
			return err
		}
		if err := strictACLLifecycleAddFile(ctx, t, fixture, "child", "source", "child.txt", []byte("child-"+fixture.name)); err != nil {
			return err
		}
	} else if err := strictACLLifecycleAddFile(ctx, t, fixture, "source", "root", "source.txt", []byte("source-"+fixture.name)); err != nil {
		return err
	}
	return strictACLLifecycleAddFile(ctx, t, fixture, "unrelated", "root", "unrelated.txt", []byte("unrelated-"+fixture.name))
}

func strictACLLifecycleCustomizeSource(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, lock bool) error {
	if err := strictACLLifecycleCustomize(ctx, t, fixture, "source", lock); err != nil {
		return err
	}
	if fixture.profile.collection {
		return strictACLLifecycleCustomize(ctx, t, fixture, "child", lock)
	}
	return nil
}

func strictACLLifecycleRequireAbsent(before strictACLLifecycleFixtureSnapshot) error {
	for key, status := range before.absent {
		if status != http.StatusNotFound {
			return fmt.Errorf("absent %s returned HTTP %d before the operation, want 404", key, status)
		}
	}
	return nil
}

func strictACLLifecycleRequireMutable(before, after *strictACLRestrictionResource, label string) error {
	left := strictACLLifecycleMutableACL(before)
	right := strictACLLifecycleMutableACL(after)
	if len(left) == 0 {
		return fmt.Errorf("%s source has no mutable ACEs", label)
	}
	if !reflect.DeepEqual(left, right) {
		return fmt.Errorf("%s mutable ACE sequence differs: before %v after %v", label, left, right)
	}
	return nil
}

func strictACLLifecycleRequireFull(before, after *strictACLRestrictionResource, label string) error {
	left := strictACLLifecycleFullACL(before)
	right := strictACLLifecycleFullACL(after)
	if !reflect.DeepEqual(left, right) {
		return fmt.Errorf("%s full ACL sequence differs: before %v after %v", label, left, right)
	}
	return nil
}

func strictACLLifecycleRequireDifferentMutable(before, after *strictACLRestrictionResource, label string) error {
	if reflect.DeepEqual(strictACLLifecycleMutableACL(before), strictACLLifecycleMutableACL(after)) {
		return fmt.Errorf("%s destination reused the source mutable ACL instead of its creation ACL", label)
	}
	return nil
}

func strictACLLifecycleMemberName(root, path string) string {
	root = strings.TrimRight(strictPrincipalMatchPath(root), "/")
	path = strings.TrimRight(strictPrincipalMatchPath(path), "/")
	return strings.TrimPrefix(path, root+"/")
}

func strictACLLifecycleCompareContent(before, after strictACLLifecycleSnapshot, label string) error {
	if before.bodyStatus != after.bodyStatus || !reflect.DeepEqual(before.body, after.body) || !reflect.DeepEqual(before.members, after.members) {
		return fmt.Errorf("%s content or membership changed", label)
	}
	return nil
}

func strictACLLifecycleRunMove(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture) error {
	if err := strictACLLifecycleCreateSource(ctx, t, fixture); err != nil {
		return err
	}
	if fixture.profile.existing {
		if err := strictACLLifecycleAddFile(ctx, t, fixture, "destination", "root", "destination.txt", []byte("old-destination-"+fixture.name)); err != nil {
			return err
		}
	} else if fixture.profile.collection {
		strictACLLifecycleAddAbsent(t, fixture, "destination", "root", "destination")
	} else {
		strictACLLifecycleAddAbsent(t, fixture, "destination", "root", "destination.txt")
	}
	if err := strictACLLifecycleCustomizeSource(ctx, t, fixture, false); err != nil {
		return err
	}
	before, err := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" MOVE before")
	if err != nil {
		return err
	}
	if err := strictACLLifecycleRequireAbsent(before); err != nil {
		return err
	}
	destination, err := strictACLLifecycleDestination(t, fixture.paths["destination"])
	if err != nil {
		return err
	}
	overwrite := "F"
	if fixture.profile.existing {
		overwrite = "T"
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MOVE", strings.TrimPrefix(fixture.paths["source"], "/"), nil, map[string]string{"Destination": destination, "Overwrite": overwrite, "Depth": "infinity"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.11 "+fixture.name+" MOVE", response)
	wantStatus := http.StatusCreated
	if fixture.profile.existing {
		wantStatus = http.StatusNoContent
	}
	if response.Status != wantStatus {
		after, captureErr := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" refused MOVE after")
		if captureErr != nil {
			return captureErr
		}
		if err := strictACLLifecycleCompareFixtures(before, after, t.Client, fixture.name+" refused MOVE"); err != nil {
			return err
		}
		if response.Status >= 400 && response.Status < 500 {
			t.Notef("19c.11 %s MOVE refused with HTTP %d and preserved every mutable ACE by leaving the source unchanged", fixture.name, response.Status)
			return nil
		}
		return fmt.Errorf("MOVE returned HTTP %d, want %d or an unchanged 4xx refusal", response.Status, wantStatus)
	}
	if err := strictACLLifecycleExpectAbsent(ctx, t, fixture.paths["source"], fixture.name+" MOVE source absence"); err != nil {
		return err
	}
	destinationResource := &strictACLLifecycleResource{key: "destination", path: fixture.paths["destination"], collection: fixture.profile.collection}
	destinationAfter, err := strictACLLifecycleCaptureResource(ctx, t, destinationResource, fixture.name+" MOVE destination")
	if err != nil {
		return err
	}
	if err := strictACLLifecycleRequireMutable(before.resources["source"].acl, destinationAfter.acl, fixture.name+" MOVE root"); err != nil {
		return err
	}
	if fixture.profile.collection {
		childPath := strictACLLifecycleChild(fixture.paths["destination"], "child.txt")
		childAfter, err := strictACLLifecycleCaptureResource(ctx, t, &strictACLLifecycleResource{key: "destination-child", path: childPath}, fixture.name+" MOVE child")
		if err != nil {
			return err
		}
		if err := strictACLLifecycleRequireMutable(before.resources["child"].acl, childAfter.acl, fixture.name+" MOVE child"); err != nil {
			return err
		}
		if !reflect.DeepEqual(childAfter.body, before.resources["child"].body) {
			return fmt.Errorf("MOVE child content differs")
		}
		if err := strictACLLifecycleCompareMembers(before.resources["source"], destinationAfter, fixture.paths["source"], fixture.paths["destination"]); err != nil {
			return err
		}
	} else if !reflect.DeepEqual(destinationAfter.body, before.resources["source"].body) {
		return fmt.Errorf("MOVE destination content differs from the source")
	}
	unrelatedAfter, err := strictACLLifecycleCaptureResource(ctx, t, fixture.resources["unrelated"], fixture.name+" MOVE unrelated")
	if err != nil {
		return err
	}
	if err := strictACLLifecycleCompareResource(before.resources["unrelated"], unrelatedAfter, t.Client, fixture.name+" MOVE unrelated"); err != nil {
		return err
	}
	rootAfter, err := strictACLLifecycleCaptureResource(ctx, t, fixture.resources["root"], fixture.name+" MOVE root members")
	if err != nil {
		return err
	}
	expected, err := strictACLLifecycleRelativeMembers(before.resources["root"].members, fixture.root)
	if err != nil {
		return err
	}
	sourceName := strictACLLifecycleMemberName(fixture.root, fixture.paths["source"])
	destinationName := strictACLLifecycleMemberName(fixture.root, fixture.paths["destination"])
	sourceType := expected[sourceName]
	delete(expected, sourceName)
	expected[destinationName] = sourceType
	actual, err := strictACLLifecycleRelativeMembers(rootAfter.members, fixture.root)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(expected, actual) {
		return fmt.Errorf("MOVE root membership = %v, want %v", actual, expected)
	}
	t.Notef("19c.11 %s MOVE preserved the ordered mutable ACE sequence; inherited and protected handling was not constrained", fixture.name)
	return nil
}

func strictACLLifecycleReadControl(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, key string) error {
	resource := fixture.resources[key]
	acl, err := strictACLLifecycleReadACL(ctx, t, resource.path, fixture.name+" "+key+" creation ACL")
	if err != nil {
		return err
	}
	resource.acl = acl
	return nil
}

func strictACLLifecycleAddControl(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, prefix string) error {
	if fixture.profile.collection {
		if err := strictACLLifecycleAddCollection(ctx, t, fixture, prefix, "root", prefix); err != nil {
			return err
		}
		return strictACLLifecycleAddFile(ctx, t, fixture, prefix+"-child", prefix, "child.txt", fixture.resources["child"].body)
	}
	return strictACLLifecycleAddFile(ctx, t, fixture, prefix, "root", prefix+".txt", fixture.resources["source"].body)
}

func strictACLLifecycleCompareUnchangedKeys(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture, before strictACLLifecycleFixtureSnapshot, keys []string, label string) error {
	for _, key := range keys {
		after, err := strictACLLifecycleCaptureResource(ctx, t, fixture.resources[key], label+" "+key)
		if err != nil {
			return err
		}
		if err := strictACLLifecycleCompareResource(before.resources[key], after, t.Client, label+" "+key); err != nil {
			return err
		}
	}
	return nil
}

func strictACLLifecycleRunCopy(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture) error {
	if err := strictACLLifecycleCreateSource(ctx, t, fixture); err != nil {
		return err
	}
	if fixture.profile.collection {
		strictACLLifecycleAddAbsent(t, fixture, "destination", "root", "destination")
	} else {
		strictACLLifecycleAddAbsent(t, fixture, "destination", "root", "destination.txt")
	}
	if err := strictACLLifecycleAddControl(ctx, t, fixture, "control-pre"); err != nil {
		return err
	}
	controlKeys := []string{"control-pre"}
	if fixture.profile.collection {
		controlKeys = append(controlKeys, "control-pre-child")
	}
	for _, key := range controlKeys {
		if err := strictACLLifecycleReadControl(ctx, t, fixture, key); err != nil {
			return err
		}
	}
	if err := strictACLLifecycleCustomizeSource(ctx, t, fixture, false); err != nil {
		return err
	}
	before, err := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" COPY before")
	if err != nil {
		return err
	}
	if err := strictACLLifecycleRequireAbsent(before); err != nil {
		return err
	}
	destination, err := strictACLLifecycleDestination(t, fixture.paths["destination"])
	if err != nil {
		return err
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "COPY", strings.TrimPrefix(fixture.paths["source"], "/"), nil, map[string]string{"Destination": destination, "Overwrite": "F", "Depth": "infinity"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.11 "+fixture.name+" COPY", response)
	if response.Status != http.StatusCreated {
		after, captureErr := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" refused COPY after")
		if captureErr != nil {
			return captureErr
		}
		if err := strictACLLifecycleCompareFixtures(before, after, t.Client, fixture.name+" refused COPY"); err != nil {
			return err
		}
		if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
			return strictACLLifecycleSkipf("COPY returned HTTP %d and left all sources and controls unchanged", response.Status)
		}
		return fmt.Errorf("COPY returned HTTP %d, want 201", response.Status)
	}
	if err := strictACLLifecycleAddControl(ctx, t, fixture, "control-post"); err != nil {
		return err
	}
	postKeys := []string{"control-post"}
	if fixture.profile.collection {
		postKeys = append(postKeys, "control-post-child")
	}
	for _, key := range postKeys {
		if err := strictACLLifecycleReadControl(ctx, t, fixture, key); err != nil {
			return err
		}
	}
	for index, preKey := range controlKeys {
		if err := strictACLLifecycleRequireFull(fixture.resources[preKey].acl, fixture.resources[postKeys[index]].acl, fixture.name+" creation-control stability"); err != nil {
			return strictACLLifecycleSkipf("individual creation ACL was unstable: %v", err)
		}
	}
	destinationResource := &strictACLLifecycleResource{key: "destination", path: fixture.paths["destination"], collection: fixture.profile.collection}
	destinationAfter, err := strictACLLifecycleCaptureResource(ctx, t, destinationResource, fixture.name+" COPY destination")
	if err != nil {
		return err
	}
	if err := strictACLLifecycleRequireFull(fixture.resources[postKeys[0]].acl, destinationAfter.acl, fixture.name+" COPY root creation ACL"); err != nil {
		return err
	}
	if err := strictACLLifecycleRequireDifferentMutable(before.resources["source"].acl, destinationAfter.acl, fixture.name+" COPY root"); err != nil {
		return err
	}
	if fixture.profile.collection {
		childPath := strictACLLifecycleChild(fixture.paths["destination"], "child.txt")
		childAfter, err := strictACLLifecycleCaptureResource(ctx, t, &strictACLLifecycleResource{key: "destination-child", path: childPath}, fixture.name+" COPY child")
		if err != nil {
			return err
		}
		if err := strictACLLifecycleRequireFull(fixture.resources["control-post-child"].acl, childAfter.acl, fixture.name+" COPY child creation ACL"); err != nil {
			return err
		}
		if err := strictACLLifecycleRequireDifferentMutable(before.resources["child"].acl, childAfter.acl, fixture.name+" COPY child"); err != nil {
			return err
		}
		if !reflect.DeepEqual(childAfter.body, before.resources["child"].body) {
			return fmt.Errorf("COPY child content differs")
		}
		if err := strictACLLifecycleCompareMembers(before.resources["source"], destinationAfter, fixture.paths["source"], fixture.paths["destination"]); err != nil {
			return err
		}
	} else if !reflect.DeepEqual(destinationAfter.body, before.resources["source"].body) {
		return fmt.Errorf("COPY destination content differs from the source")
	}
	unchanged := []string{"source", "control-pre", "unrelated"}
	if fixture.profile.collection {
		unchanged = []string{"source", "child", "control-pre", "control-pre-child", "unrelated"}
	}
	if err := strictACLLifecycleCompareUnchangedKeys(ctx, t, fixture, before, unchanged, fixture.name+" COPY source and controls"); err != nil {
		return err
	}
	t.Notef("19c.11 %s COPY matched fresh individual-creation ACLs rather than cloning the source ACL", fixture.name)
	return nil
}

func strictACLLifecycleAppendPrivilege(resource *strictACLRestrictionResource, principal, privilege string) []*strictXMLNode {
	nodes := append([]*strictXMLNode(nil), strictACLRestrictionDirectNodes(resource)...)
	return append(nodes, strictACEvaluationMakeACE(principal, true, []strictACEvaluationKey{{space: davNamespace, local: privilege}}))
}

func strictACLLifecycleLockPreflight(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture) error {
	path := fixture.paths["source"]
	response, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", strings.TrimPrefix(path, "/"), nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.11 "+fixture.name+" OPTIONS", response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		return strictACLLifecycleSkipf("OPTIONS returned HTTP %d", response.Status)
	}
	if response.Status != http.StatusOK {
		return fmt.Errorf("OPTIONS returned HTTP %d, want 200", response.Status)
	}
	if !hasToken(davTokens(response.Headers), "2") {
		return strictACLLifecycleSkipf("resource does not advertise Class 2")
	}
	return nil
}

func strictACLLifecycleCreateLock(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture) (string, error) {
	path := fixture.paths["source"]
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", strings.TrimPrefix(path, "/"), strictClass2LockBody("exclusive", ""), map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return "", err
	}
	strictNoteStatus(t, "19c.11 "+fixture.name+" owner LOCK", response)
	if response.Status != http.StatusOK {
		if response.Status >= 400 && response.Status < 500 {
			return "", strictACLLifecycleSkipf("owner LOCK returned HTTP %d", response.Status)
		}
		return "", fmt.Errorf("owner LOCK returned HTTP %d, want 200", response.Status)
	}
	actives, ok := strictClass2ResponseActives(t, "19c.11 "+fixture.name+" owner LOCK", response)
	if !ok {
		return "", fmt.Errorf("owner LOCK returned an invalid activelock")
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	if token == "" && len(actives) == 1 {
		token = actives[0].token
	}
	if token != "" {
		fixture.state.locks = append(fixture.state.locks, strictACLLifecycleLock{path: path, token: token})
	}
	if token == "" || len(actives) != 1 || actives[0].token != token || !actives[0].write || actives[0].scope != "exclusive" || actives[0].depth != "0" || !strictClass2TokenURI(token) {
		return "", fmt.Errorf("owner LOCK returned mismatched token, scope, depth, or write lock type")
	}
	if actives[0].lockroot != "" && !strictClass2SameHref(actives[0].lockroot, path) {
		return "", fmt.Errorf("owner LOCK lockroot = %q, want %q", actives[0].lockroot, path)
	}
	if actives[0].timeout != "" {
		if _, ok := strictClass2TimeoutValue(actives[0].timeout); !ok {
			return "", fmt.Errorf("owner LOCK returned invalid timeout %q", actives[0].timeout)
		}
	}
	return token, nil
}

func strictACLLifecycleRunLock(ctx context.Context, t *harness.T, fixture *strictACLLifecycleFixture) error {
	if err := strictACLLifecycleCreateSource(ctx, t, fixture); err != nil {
		return err
	}
	if err := strictACLLifecycleCustomizeSource(ctx, t, fixture, true); err != nil {
		return err
	}
	if err := strictACLLifecycleLockPreflight(ctx, t, fixture); err != nil {
		return err
	}
	source := fixture.resources["source"]
	beforeControl, err := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" pre-lock control before")
	if err != nil {
		return err
	}
	preNodes := strictACLLifecycleAppendPrivilege(source.acl, fixture.state.secondPrincipal, "write-properties")
	preACL, response, err := strictACLLifecycleApplyACL(ctx, t, source.acl, preNodes, true, "", fixture.name+" pre-lock second-user ACL")
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		after, captureErr := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" refused pre-lock control after")
		if captureErr != nil {
			return captureErr
		}
		if err := strictACLLifecycleCompareFixtures(beforeControl, after, t.Client, fixture.name+" refused pre-lock control"); err != nil {
			return err
		}
		if response.Status >= 400 && response.Status < 500 {
			return strictACLLifecycleSkipf("second-user pre-lock ACL control returned HTTP %d", response.Status)
		}
		return fmt.Errorf("second-user pre-lock ACL control returned HTTP %d", response.Status)
	}
	source.acl = preACL
	beforeLock, err := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" LOCK before")
	if err != nil {
		return err
	}
	token, err := strictACLLifecycleCreateLock(ctx, t, fixture)
	if err != nil {
		if strictACLLifecycleIsSkip(err) {
			after, captureErr := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" refused LOCK after")
			if captureErr != nil {
				return captureErr
			}
			if compareErr := strictACLLifecycleCompareFixtures(beforeLock, after, t.Client, fixture.name+" refused LOCK"); compareErr != nil {
				return compareErr
			}
		}
		return err
	}
	ownerNodes := strictACLLifecycleAppendPrivilege(source.acl, fixture.state.secondPrincipal, "bind")
	ownerACL, response, err := strictACLLifecycleApplyACL(ctx, t, source.acl, ownerNodes, false, token, fixture.name+" lock-owner ACL")
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fmt.Errorf("lock owner ACL returned HTTP %d, want 200/204", response.Status)
	}
	source.acl = ownerACL
	beforeProbe, err := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" non-owner probe before")
	if err != nil {
		return err
	}
	probeNodes := strictACLLifecycleAppendPrivilege(source.acl, fixture.state.secondPrincipal, "unbind")
	_, response, err = strictACLLifecycleApplyACL(ctx, t, source.acl, probeNodes, true, token, fixture.name+" non-owner locked ACL")
	if err != nil {
		return err
	}
	afterProbe, captureErr := strictACLLifecycleCaptureFixture(ctx, t, fixture, fixture.name+" non-owner probe after")
	if captureErr != nil {
		return captureErr
	}
	if response.Status >= 200 && response.Status < 300 {
		return fmt.Errorf("non-owner locked ACL was accepted with HTTP %d", response.Status)
	}
	if response.Status < 400 || response.Status >= 500 {
		return fmt.Errorf("non-owner locked ACL returned HTTP %d, want a 4xx refusal", response.Status)
	}
	if err := strictACLLifecycleCompareFixtures(beforeProbe, afterProbe, t.Client, fixture.name+" non-owner locked ACL"); err != nil {
		return err
	}
	t.Notef("19c.11 %s non-owner locked ACL was refused with HTTP %d and no ACL, content, or membership change", fixture.name, response.Status)
	unlock, err := t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", strings.TrimPrefix(fixture.paths["source"], "/"), nil, map[string]string{"Lock-Token": "<" + token + ">"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19c.11 "+fixture.name+" owner UNLOCK", unlock)
	if unlock.Status < 200 || unlock.Status >= 300 {
		return fmt.Errorf("owner UNLOCK returned HTTP %d", unlock.Status)
	}
	postNodes := strictACLLifecycleAppendPrivilege(source.acl, fixture.state.secondPrincipal, "read-current-user-privilege-set")
	postACL, response, err := strictACLLifecycleApplyACL(ctx, t, source.acl, postNodes, true, "", fixture.name+" post-unlock second-user ACL")
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fmt.Errorf("post-unlock second-user ACL returned HTTP %d, want 200/204", response.Status)
	}
	source.acl = postACL
	unrelatedAfter, err := strictACLLifecycleCaptureResource(ctx, t, fixture.resources["unrelated"], fixture.name+" LOCK unrelated")
	if err != nil {
		return err
	}
	if err := strictACLLifecycleCompareResource(beforeLock.resources["unrelated"], unrelatedAfter, t.Client, fixture.name+" LOCK unrelated"); err != nil {
		return err
	}
	sourceAfter, err := strictACLLifecycleCaptureResource(ctx, t, source, fixture.name+" LOCK final content")
	if err != nil {
		return err
	}
	if err := strictACLLifecycleCompareContent(beforeLock.resources["source"], sourceAfter, fixture.name+" LOCK source"); err != nil {
		return err
	}
	if fixture.profile.collection {
		childAfter, err := strictACLLifecycleCaptureResource(ctx, t, fixture.resources["child"], fixture.name+" LOCK child")
		if err != nil {
			return err
		}
		if err := strictACLLifecycleCompareResource(beforeLock.resources["child"], childAfter, t.Client, fixture.name+" LOCK child"); err != nil {
			return err
		}
	}
	t.Notef("19c.11 %s proved second-user ACL capability before and after the owner's lock, with only the owner allowed to modify mutable ACEs while locked", fixture.name)
	return nil
}
