package groups

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/harness"
)

type strictAutoVersionPlainResource struct {
	current      string
	controlled   bool
	checkedOut   bool
	history      string
	autoVersion  string
	autoPresent  bool
	body         string
	color        string
	colorPresent bool
	resourceType string
}

func strictAutoVersionCapturePlain(ctx context.Context, t *harness.T, path, label string) (*strictAutoVersionPlainResource, error) {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, "checked-in", "checked-out", "version-history", "auto-version")
	if err != nil {
		return nil, err
	}
	_, checkedIn, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "checked-in", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	_, checkedOut, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "checked-out", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if checkedIn == http.StatusOK && checkedOut == http.StatusOK {
		return nil, fmt.Errorf("%s resource is both checked in and checked out", label)
	}
	result := &strictAutoVersionPlainResource{controlled: checkedIn == http.StatusOK || checkedOut == http.StatusOK, checkedOut: checkedOut == http.StatusOK}
	if result.controlled {
		if result.checkedOut {
			result.current, err = strictVersionLifecycleHref(t.Client, resource, "checked-out")
		} else {
			result.current, err = strictVersionLifecycleHref(t.Client, resource, "checked-in")
		}
		if err != nil {
			return nil, err
		}
	}
	historyNode, historyStatus, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "version-history", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if result.controlled {
		if historyStatus != http.StatusOK {
			return nil, fmt.Errorf("%s controlled resource omitted DAV:version-history", label)
		}
		result.history, err = strictVersionLifecycleHref(t.Client, resource, "version-history")
		if err != nil {
			return nil, err
		}
	} else if historyStatus != http.StatusNotFound {
		return nil, fmt.Errorf("%s non-controlled resource exposes DAV:version-history", label)
	}
	autoNode, autoStatus, err := strictVersionLifecycleRequireProperty(resource.target, davNamespace, "auto-version", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	result.autoPresent = autoStatus == http.StatusOK
	if result.autoPresent {
		result.autoVersion, err = strictAutoVersionValue(resource)
		if err != nil {
			return nil, err
		}
	} else if result.controlled {
		return nil, fmt.Errorf("%s controlled resource omitted DAV:auto-version", label)
	}
	if autoNode != nil && autoStatus == http.StatusNotFound && len(autoNode.Children) != 0 {
		return nil, fmt.Errorf("%s absent auto-version contains content", label)
	}
	if historyNode != nil && historyStatus == http.StatusNotFound && len(historyNode.Children) != 0 {
		return nil, fmt.Errorf("%s absent version-history contains content", label)
	}
	colorNode, colorStatus, err := strictVersionLifecycleRequireProperty(resource.target, testNamespace, "color", http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	result.colorPresent = colorStatus == http.StatusOK
	if result.colorPresent {
		if len(colorNode.Children) != 0 {
			return nil, fmt.Errorf("%s color contains child elements", label)
		}
		result.color = colorNode.Text
	}
	result.resourceType, err = strictVersionLifecycleResourceType(resource)
	if err != nil {
		return nil, err
	}
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" GET", response)
	if response.Status != http.StatusOK {
		return nil, fmt.Errorf("%s GET returned HTTP %d, want 200", label, response.Status)
	}
	result.body = string(response.Body)
	return result, nil
}

func strictAutoVersionVCFromBaseline(state *strictAutoVersionState, path, history string, prefixes []string, collection bool, baseline *strictAutoVersionSnapshot) (*strictAutoVersionVC, error) {
	if baseline.resource.checkedOut {
		return nil, fmt.Errorf("new version-controlled resource %s is checked out", path)
	}
	old := baseline.resource.current
	oldVersion, ok := baseline.versions[old]
	if !ok {
		return nil, fmt.Errorf("new history %s omitted initial version %s", history, old)
	}
	vc := &strictAutoVersionVC{target: path, history: history, old: old, targetType: baseline.resource.resourceType, oldVersion: oldVersion, prefixes: prefixes, collection: collection}
	state.addHistory(history)
	expected := strictAutoVersionLinearExpectation(vc, strictAutoVersionExpectOptions{
		newPath: old, body: baseline.resource.body, color: baseline.resource.color,
		autoVersion: baseline.resource.autoVersion, mode: strictAutoVersionExistingCheckedIn,
		lockTokens: baseline.resource.lockTokens, bindings: oldVersion.bindings, members: nil,
	})
	if err := strictAutoVersionCompare(baseline, expected); err != nil {
		return nil, err
	}
	return vc, nil
}

func strictAutoVersionCopy(ctx context.Context, t *harness.T, source, destination, overwrite, label string) error {
	header, err := strictAutoVersionDestination(t, destination)
	if err != nil {
		return err
	}
	response, err := strictAutoVersionRequest(ctx, t, "COPY", source, nil, map[string]string{"Destination": header, "Depth": "0", "Overwrite": overwrite}, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 201/204", label, response.Status)
	}
	return nil
}

func strictAutoVersionMove(ctx context.Context, t *harness.T, source, destination, overwrite, label string) error {
	header, err := strictAutoVersionDestination(t, destination)
	if err != nil {
		return err
	}
	response, err := strictAutoVersionRequest(ctx, t, "MOVE", source, nil, map[string]string{"Destination": header, "Overwrite": overwrite}, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusCreated && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 201/204", label, response.Status)
	}
	return nil
}

func strictAutoVersionDelete(ctx context.Context, t *harness.T, path, label string) error {
	response, err := strictAutoVersionRequest(ctx, t, http.MethodDelete, path, nil, nil, label)
	if err != nil {
		return err
	}
	if response.Status != http.StatusOK && response.Status != http.StatusNoContent {
		return fmt.Errorf("%s returned HTTP %d, want 200/204", label, response.Status)
	}
	return nil
}

func strictAutoVersionExpectAbsent(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodGet, Path: path, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" absence", response)
	if response.Status != http.StatusNotFound {
		return fmt.Errorf("%s GET returned HTTP %d, want 404", label, response.Status)
	}
	return nil
}

func strictAutoVersionCopyNew(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
	fixture, err := strictAutoVersionNewFixture(ctx, t, state, "copy-new-destination")
	if err != nil {
		return err
	}
	source, err := fixture.addFile(ctx, t, "source.txt", "source-v1", "purple")
	if err != nil {
		return err
	}
	sourceVC, err := fixture.makeVC(ctx, t, source, false)
	if err != nil {
		return err
	}
	if err := fixture.setAuto(ctx, t, sourceVC, "checkout-checkin"); err != nil {
		return err
	}
	before, err := strictAutoVersionCapture(ctx, t, state, source, sourceVC.history, false, "19c.14 copy-new-destination source before")
	if err != nil {
		return err
	}
	destination := strictAutoVersionChild(fixture.root, "copied.txt")
	strictAutoVersionTrackDestination(t, state, destination)
	if err := strictAutoVersionCopy(ctx, t, source, destination, "F", "19c.14 copy-new-destination COPY"); err != nil {
		return err
	}
	after, err := strictAutoVersionCapture(ctx, t, state, source, sourceVC.history, false, "19c.14 copy-new-destination source after")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("19c.14 copy-new-destination changed the source resource or history")
	}
	plain, err := strictAutoVersionCapturePlain(ctx, t, destination, "19c.14 copy-new-destination destination")
	if err != nil {
		return err
	}
	if plain.body != "source-v1" || !plain.colorPresent || plain.color != "purple" {
		return fmt.Errorf("19c.14 copy-new-destination content/color = %q/%q, want source-v1/purple", plain.body, plain.color)
	}
	if !plain.controlled {
		if plain.autoPresent || strings.Contains(plain.resourceType, "version-controlled") || strings.Contains(plain.resourceType, "checked-in") || strings.Contains(plain.resourceType, "checked-out") {
			return fmt.Errorf("19c.14 copy-new-destination copied versioning properties to a non-controlled resource")
		}
		return nil
	}
	if plain.checkedOut || plain.history == sourceVC.history || plain.current == sourceVC.old {
		return fmt.Errorf("19c.14 copy-new-destination did not create an independent checked-in history")
	}
	if !strictVersionLifecyclePrefixMatch(plain.history, sourceVC.prefixes) || !strictVersionLifecyclePrefixMatch(plain.current, sourceVC.prefixes) {
		return strictACEvaluationSkipf("19c.14 copy-new-destination automatically created a history outside the preflighted collections")
	}
	baseline, err := strictAutoVersionCapture(ctx, t, state, destination, plain.history, false, "19c.14 copy-new-destination automatic VC baseline")
	if err != nil {
		return err
	}
	_, err = strictAutoVersionVCFromBaseline(state, destination, plain.history, sourceVC.prefixes, false, baseline)
	return err
}

func strictAutoVersionCopyExisting(ctx context.Context, t *harness.T, state *strictAutoVersionState, value string) error {
	name := "copy-existing-" + value
	fixture, err := strictAutoVersionNewFixture(ctx, t, state, name)
	if err != nil {
		return err
	}
	source, err := fixture.addFile(ctx, t, "source.txt", "source-v1", "purple")
	if err != nil {
		return err
	}
	sourceVC, err := fixture.makeVC(ctx, t, source, false)
	if err != nil {
		return err
	}
	destination, err := fixture.addFile(ctx, t, "destination.txt", "destination-v1", "blue")
	if err != nil {
		return err
	}
	destinationVC, err := fixture.makeVC(ctx, t, destination, false)
	if err != nil {
		return err
	}
	if err := fixture.setAuto(ctx, t, destinationVC, value); err != nil {
		return err
	}
	before, err := strictAutoVersionCapture(ctx, t, state, source, sourceVC.history, false, "19c.14 "+name+" source before")
	if err != nil {
		return err
	}
	if err := strictAutoVersionCopy(ctx, t, source, destination, "T", "19c.14 "+name+" COPY"); err != nil {
		return err
	}
	after, err := strictAutoVersionCapture(ctx, t, state, source, sourceVC.history, false, "19c.14 "+name+" source after")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("19c.14 %s changed the source resource or history", name)
	}
	if value == "checkout" {
		return strictAutoVersionExpectLinear(ctx, t, state, destinationVC, strictAutoVersionExpectOptions{
			newPath: destinationVC.old, body: "source-v1", color: "purple", autoVersion: value,
			mode: strictAutoVersionExistingCheckedOut,
		}, "19c.14 "+name+" destination")
	}
	_, err = strictAutoVersionExpectCheckedInNew(ctx, t, fixture, destinationVC, "source-v1", "purple", value, nil, nil, nil, true, "19c.14 "+name+" destination")
	return err
}

func strictAutoVersionMovePreserves(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
	fixture, vc, err := strictAutoVersionNewFileVC(ctx, t, state, "move-preserves-versioning", "checkout-unlocked-checkin")
	if err != nil {
		return err
	}
	before, err := strictAutoVersionCapture(ctx, t, state, vc.target, vc.history, false, "19c.14 move-preserves-versioning before")
	if err != nil {
		return err
	}
	destination := strictAutoVersionChild(fixture.root, "moved.txt")
	strictAutoVersionTrackDestination(t, state, destination)
	if err := strictAutoVersionMove(ctx, t, vc.target, destination, "F", "19c.14 move-preserves-versioning MOVE"); err != nil {
		return err
	}
	if err := strictAutoVersionExpectAbsent(ctx, t, vc.target, "19c.14 move-preserves-versioning source"); err != nil {
		return err
	}
	after, err := strictAutoVersionCapture(ctx, t, state, destination, vc.history, false, "19c.14 move-preserves-versioning destination")
	if err != nil {
		return err
	}
	expected := strictAutoVersionExpectation{resource: before.resource, root: before.history.root, versions: before.versions}
	if err := strictAutoVersionCompare(after, expected); err != nil {
		return fmt.Errorf("19c.14 move-preserves-versioning did not preserve versioning state: %w", err)
	}
	return nil
}

func strictAutoVersionDeleteNoAuto(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
	_, vc, err := strictAutoVersionNewFileVC(ctx, t, state, "delete-no-auto-version", "checkout-checkin")
	if err != nil {
		return err
	}
	before, err := strictAutoVersionCapture(ctx, t, state, vc.target, vc.history, false, "19c.14 delete-no-auto-version before")
	if err != nil {
		return err
	}
	if err := strictAutoVersionDelete(ctx, t, vc.target, "19c.14 delete-no-auto-version DELETE"); err != nil {
		return err
	}
	if err := strictAutoVersionExpectAbsent(ctx, t, vc.target, "19c.14 delete-no-auto-version target"); err != nil {
		return err
	}
	history, versions, err := strictAutoVersionCaptureHistory(ctx, t, state, vc.history, false, "19c.14 delete-no-auto-version history")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before.history, history) || !reflect.DeepEqual(before.versions, versions) {
		return fmt.Errorf("19c.14 delete-no-auto-version changed history or created an automatic version")
	}
	return nil
}

func strictAutoVersionNewCollectionVC(ctx context.Context, t *harness.T, state *strictAutoVersionState, name, parentAuto string) (*strictAutoVersionFixture, *strictAutoVersionVC, *strictAutoVersionVC, error) {
	fixture, err := strictAutoVersionNewFixture(ctx, t, state, name)
	if err != nil {
		return nil, nil, nil, err
	}
	parent, err := fixture.addCollection(ctx, t, "parent")
	if err != nil {
		return nil, nil, nil, err
	}
	child, err := fixture.addFile(ctx, t, "parent/child.txt", "child-v1", "purple")
	if err != nil {
		return nil, nil, nil, err
	}
	childVC, err := fixture.makeVC(ctx, t, child, false)
	if err != nil {
		return nil, nil, nil, err
	}
	parentVC, err := fixture.makeVC(ctx, t, parent, true)
	if err != nil {
		return nil, nil, nil, err
	}
	if parentVC.oldVersion.bindings["child.txt"] != childVC.history {
		return nil, nil, nil, fmt.Errorf("19c.14 %s initial collection binding = %q, want %s", name, parentVC.oldVersion.bindings["child.txt"], childVC.history)
	}
	if err := fixture.setAuto(ctx, t, parentVC, parentAuto); err != nil {
		return nil, nil, nil, err
	}
	return fixture, parentVC, childVC, nil
}

func strictAutoVersionCollectionDelete(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
	fixture, parentVC, childVC, err := strictAutoVersionNewCollectionVC(ctx, t, state, "collection-delete-checkout-checkin", "checkout-checkin")
	if err != nil {
		return err
	}
	beforeChild, err := strictAutoVersionCapture(ctx, t, state, childVC.target, childVC.history, false, "19c.14 collection-delete-checkout-checkin child before")
	if err != nil {
		return err
	}
	if err := strictAutoVersionDelete(ctx, t, childVC.target, "19c.14 collection-delete-checkout-checkin DELETE"); err != nil {
		return err
	}
	if err := strictAutoVersionExpectAbsent(ctx, t, childVC.target, "19c.14 collection-delete-checkout-checkin child"); err != nil {
		return err
	}
	if _, err := strictAutoVersionExpectCheckedInNew(ctx, t, fixture, parentVC, "", "blue", "checkout-checkin", nil, map[string]string{}, []string{parentVC.target}, true, "19c.14 collection-delete-checkout-checkin parent"); err != nil {
		return err
	}
	history, versions, err := strictAutoVersionCaptureHistory(ctx, t, state, childVC.history, false, "19c.14 collection-delete-checkout-checkin child history")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(beforeChild.history, history) || !reflect.DeepEqual(beforeChild.versions, versions) {
		return fmt.Errorf("19c.14 collection-delete-checkout-checkin changed the deleted child's history")
	}
	return nil
}

func strictAutoVersionCollectionMove(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
	_, parentVC, childVC, err := strictAutoVersionNewCollectionVC(ctx, t, state, "collection-move-checkout", "checkout")
	if err != nil {
		return err
	}
	beforeChild, err := strictAutoVersionCapture(ctx, t, state, childVC.target, childVC.history, false, "19c.14 collection-move-checkout child before")
	if err != nil {
		return err
	}
	destination := strictAutoVersionChild(parentVC.target, "renamed.txt")
	strictAutoVersionTrackDestination(t, state, destination)
	if err := strictAutoVersionMove(ctx, t, childVC.target, destination, "F", "19c.14 collection-move-checkout MOVE"); err != nil {
		return err
	}
	if err := strictAutoVersionExpectAbsent(ctx, t, childVC.target, "19c.14 collection-move-checkout source"); err != nil {
		return err
	}
	if err := strictAutoVersionExpectLinear(ctx, t, state, parentVC, strictAutoVersionExpectOptions{
		newPath: parentVC.old, body: "", color: "blue", autoVersion: "checkout",
		mode: strictAutoVersionExistingCheckedOut, members: []string{parentVC.target, destination},
	}, "19c.14 collection-move-checkout parent"); err != nil {
		return err
	}
	afterChild, err := strictAutoVersionCapture(ctx, t, state, destination, childVC.history, false, "19c.14 collection-move-checkout child destination")
	if err != nil {
		return err
	}
	expected := strictAutoVersionExpectation{resource: beforeChild.resource, root: beforeChild.history.root, versions: beforeChild.versions}
	if err := strictAutoVersionCompare(afterChild, expected); err != nil {
		return fmt.Errorf("19c.14 collection-move-checkout did not preserve the child: %w", err)
	}
	return nil
}

func strictAutoVersionCollectionRefusal(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
	_, parentVC, childVC, err := strictAutoVersionNewCollectionVC(ctx, t, state, "collection-delete-locked-checkout-refused", "locked-checkout")
	if err != nil {
		return err
	}
	beforeParent, err := strictAutoVersionCapture(ctx, t, state, parentVC.target, parentVC.history, true, "19c.14 collection-delete-locked-checkout-refused parent before")
	if err != nil {
		return err
	}
	beforeChild, err := strictAutoVersionCapture(ctx, t, state, childVC.target, childVC.history, false, "19c.14 collection-delete-locked-checkout-refused child before")
	if err != nil {
		return err
	}
	response, err := strictAutoVersionRequest(ctx, t, http.MethodDelete, childVC.target, nil, nil, "19c.14 collection-delete-locked-checkout-refused DELETE")
	if err != nil {
		return err
	}
	responseErr := strictWrongStateTopLevelError(response, "cannot-modify-checked-in-parent")
	afterParent, err := strictAutoVersionCapture(ctx, t, state, parentVC.target, parentVC.history, true, "19c.14 collection-delete-locked-checkout-refused parent after")
	if err != nil {
		return err
	}
	afterChild, err := strictAutoVersionCapture(ctx, t, state, childVC.target, childVC.history, false, "19c.14 collection-delete-locked-checkout-refused child after")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(beforeParent, afterParent) || !reflect.DeepEqual(beforeChild, afterChild) {
		return fmt.Errorf("19c.14 collection-delete-locked-checkout-refused changed parent, child, history, or membership state")
	}
	return responseErr
}

func strictAutoVersionCollectionNonversioned(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
	fixture, err := strictAutoVersionNewFixture(ctx, t, state, "collection-nonversioned-binding")
	if err != nil {
		return err
	}
	parent, err := fixture.addCollection(ctx, t, "parent")
	if err != nil {
		return err
	}
	parentVC, err := fixture.makeVC(ctx, t, parent, true)
	if err != nil {
		return err
	}
	if len(parentVC.oldVersion.bindings) != 0 {
		return fmt.Errorf("19c.14 collection-nonversioned-binding initial bindings = %v, want empty", parentVC.oldVersion.bindings)
	}
	if err := fixture.setAuto(ctx, t, parentVC, "locked-checkout"); err != nil {
		return err
	}
	before, err := strictAutoVersionCapture(ctx, t, state, parent, parentVC.history, true, "19c.14 collection-nonversioned-binding before")
	if err != nil {
		return err
	}
	plainPath := strictAutoVersionChild(parent, "plain.txt")
	strictAutoVersionTrackDestination(t, state, plainPath)
	response, err := strictAutoVersionRequest(ctx, t, http.MethodPut, plainPath, []byte("plain"), map[string]string{"Content-Type": "text/plain; charset=utf-8"}, "19c.14 collection-nonversioned-binding PUT")
	if err != nil {
		return err
	}
	if response.Status < 200 || response.Status >= 300 {
		after, captureErr := strictAutoVersionCapture(ctx, t, state, parent, parentVC.history, true, "19c.14 collection-nonversioned-binding refused readback")
		if captureErr != nil {
			return captureErr
		}
		if !reflect.DeepEqual(before, after) {
			return fmt.Errorf("19c.14 collection-nonversioned-binding refused PUT changed parent state")
		}
		return strictACEvaluationSkipf("19c.14 collection-nonversioned-binding PUT returned HTTP %d with unchanged parent state", response.Status)
	}
	plain, err := strictAutoVersionCapturePlain(ctx, t, plainPath, "19c.14 collection-nonversioned-binding plain child")
	if err != nil {
		return err
	}
	if plain.controlled {
		return strictACEvaluationSkipf("19c.14 collection-nonversioned-binding server automatically placed the new member under version control")
	}
	if plain.body != "plain" || plain.autoPresent {
		return fmt.Errorf("19c.14 collection-nonversioned-binding invalid plain child state")
	}
	if err := strictAutoVersionExpectLinear(ctx, t, state, parentVC, strictAutoVersionExpectOptions{
		newPath: parentVC.old, body: before.resource.body, color: before.resource.color, autoVersion: "locked-checkout",
		mode: strictAutoVersionExistingCheckedIn, lockTokens: before.resource.lockTokens,
		members: []string{parent, plainPath},
	}, "19c.14 collection-nonversioned-binding after PUT"); err != nil {
		return err
	}
	if err := strictAutoVersionDelete(ctx, t, plainPath, "19c.14 collection-nonversioned-binding DELETE"); err != nil {
		return err
	}
	if err := strictAutoVersionExpectAbsent(ctx, t, plainPath, "19c.14 collection-nonversioned-binding plain child"); err != nil {
		return err
	}
	after, err := strictAutoVersionCapture(ctx, t, state, parent, parentVC.history, true, "19c.14 collection-nonversioned-binding after DELETE")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(before, after) {
		return fmt.Errorf("19c.14 collection-nonversioned-binding changed checked-in parent state")
	}
	return nil
}

var strictAutoVersionMethodProfiles = []strictAutoVersionProfile{
	{name: "copy-new-destination", run: strictAutoVersionCopyNew},
	{name: "copy-existing-checkout-checkin", run: func(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
		return strictAutoVersionCopyExisting(ctx, t, state, "checkout-checkin")
	}},
	{name: "copy-existing-checkout", run: func(ctx context.Context, t *harness.T, state *strictAutoVersionState) error {
		return strictAutoVersionCopyExisting(ctx, t, state, "checkout")
	}},
	{name: "move-preserves-versioning", run: strictAutoVersionMovePreserves},
	{name: "delete-no-auto-version", run: strictAutoVersionDeleteNoAuto},
	{name: "collection-delete-checkout-checkin", run: strictAutoVersionCollectionDelete},
	{name: "collection-move-checkout", run: strictAutoVersionCollectionMove},
	{name: "collection-delete-locked-checkout-refused", run: strictAutoVersionCollectionRefusal},
	{name: "collection-nonversioned-binding", run: strictAutoVersionCollectionNonversioned},
}

func init() {
	strictAutoVersionProfiles = append(strictAutoVersionProfiles, strictAutoVersionMethodProfiles...)
}
