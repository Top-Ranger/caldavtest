package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictVersionWrongStateProfile struct {
	name string
	run  func(context.Context, *harness.T, *strictVersionWrongStateFixture) error
}

func strictWrongStateRunProfile(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, profile strictVersionWrongStateProfile) (bool, error) {
	fixture, err := strictWrongStateNewFixture(ctx, t, state, profile.name)
	if err != nil {
		if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) {
			t.Notef("reduced coverage: %s setup: %v", profile.name, err)
			return false, nil
		}
		return false, strictWrongStateProfileError(t, "19c.9 "+profile.name+" setup", err)
	}
	if err := profile.run(ctx, t, fixture); err != nil {
		if strictACEvaluationIsSkip(err) || errors.Is(err, fixtures.ErrUnsupported) {
			t.Notef("reduced coverage: %s: %v", profile.name, err)
			return false, nil
		}
		return false, strictWrongStateProfileError(t, "19c.9 "+profile.name, err)
	}
	t.Notef("19c.9 completed %s", profile.name)
	return true, nil
}

func strictWrongStateNewPlainFile(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, name string) (*strictVersionWrongStateFixture, string, error) {
	fixture, err := strictWrongStateNewFixture(ctx, t, state, name)
	if err != nil {
		return nil, "", err
	}
	target, err := fixture.addFile(ctx, t, "target.txt", "plain-"+name, "blue")
	if err != nil {
		return nil, "", err
	}
	if _, err := strictWrongStatePreflight(ctx, t, target, "19c.9 "+name); err != nil {
		return nil, "", err
	}
	return fixture, target, nil
}

func strictWrongStateNewFileVC(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, name, body string) (*strictVersionWrongStateFixture, string, string, string, error) {
	fixture, err := strictWrongStateNewFixture(ctx, t, state, name)
	if err != nil {
		return nil, "", "", "", err
	}
	target, err := fixture.addFile(ctx, t, "target.txt", body, "blue")
	if err != nil {
		return nil, "", "", "", err
	}
	version, history, err := fixture.makeVC(ctx, t, target, false)
	if err != nil {
		return nil, "", "", "", err
	}
	return fixture, target, version, history, nil
}

func strictWrongStateNewCollectionVC(ctx context.Context, t *harness.T, state *strictVersionWrongStateState, name string) (*strictVersionWrongStateFixture, string, string, string, error) {
	fixture, err := strictWrongStateNewFixture(ctx, t, state, name)
	if err != nil {
		return nil, "", "", "", err
	}
	target, err := fixture.addCollection(ctx, t, "collection")
	if err != nil {
		return nil, "", "", "", err
	}
	version, history, err := fixture.makeVC(ctx, t, target, true)
	if err != nil {
		return nil, "", "", "", err
	}
	return fixture, target, version, history, nil
}

func strictWrongStateColorProperty(value string) []byte {
	return dav.PropPatchSetBody(`<X:color xmlns:X="` + testNamespace + `">` + xmlEsc(value) + `</X:color>`)
}

func strictWrongStateCheckedInProperty(href string) []byte {
	return dav.PropPatchSetBody(`<D:checked-in xmlns:D="DAV:"><D:href>` + xmlEsc(href) + `</D:href></D:checked-in>`)
}

func strictWrongStatePredecessorProperty(hrefs ...string) []byte {
	var builder strings.Builder
	builder.WriteString(`<D:predecessor-set xmlns:D="DAV:">`)
	for _, href := range hrefs {
		builder.WriteString("<D:href>")
		builder.WriteString(xmlEsc(href))
		builder.WriteString("</D:href>")
	}
	builder.WriteString("</D:predecessor-set>")
	return dav.PropPatchSetBody(builder.String())
}

func strictWrongStateAutoProperty(value string) []byte {
	if value == "" {
		return dav.PropPatchSetBody(`<D:auto-version xmlns:D="DAV:"/>`)
	}
	return dav.PropPatchSetBody(`<D:auto-version xmlns:D="DAV:"><D:` + value + `/></D:auto-version>`)
}

func (f *strictVersionWrongStateFixture) patchSetup(ctx context.Context, t *harness.T, path string, body []byte, key strictWrongStatePropertyKey, headers map[string]string, label string) error {
	before, err := f.capture(ctx, t, true, label+" before")
	if err != nil {
		return err
	}
	if headers == nil {
		headers = map[string]string{}
	}
	headers["Content-Type"] = "application/xml; charset=utf-8"
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", strings.TrimPrefix(path, "/"), body, headers)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	refused, err := strictWrongStatePatchRefusal(response, path, key, t.Client)
	if err != nil {
		return err
	}
	if refused {
		after, err := f.capture(ctx, t, false, label+" refused readback")
		if err != nil {
			return err
		}
		if err := strictWrongStateCompare(before, after); err != nil {
			return err
		}
		return strictACEvaluationSkipf("%s was refused with HTTP %d and left state unchanged", label, response.Status)
	}
	if err := strictWrongStatePatchSuccess(response, path, key, t.Client); err != nil {
		return err
	}
	return nil
}

func (f *strictVersionWrongStateFixture) skipIfAutoAllows(ctx context.Context, t *harness.T, path, label string) error {
	value, err := strictWrongStateAutoVersion(ctx, t, path, label+" auto-version")
	if err != nil {
		return err
	}
	if strictWrongStateAutoAllowsUnlocked(value) {
		return strictACEvaluationSkipf("%s permits unlocked modification with DAV:auto-version=%s", label, value)
	}
	return nil
}

func strictWrongStateExpectHrefs(ctx context.Context, t *harness.T, path, label, property string, expected ...string) error {
	resource, err := strictVersionLifecycleRead(ctx, t, path, label, property)
	if err != nil {
		return err
	}
	return strictVersionLifecycleExpectHrefs(t.Client, resource, property, expected...)
}

var strictWrongStateProfiles = []strictVersionWrongStateProfile{
	{name: "put-checked-in", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		if _, _, err := f.makeVC(ctx, t, target, false); err != nil {
			return err
		}
		if err := f.skipIfAutoAllows(ctx, t, target, "put-checked-in"); err != nil {
			return err
		}
		return f.probe(ctx, t, "PUT", target, []byte("must-not-write"), map[string]string{"Content-Type": "text/plain; charset=utf-8"}, "cannot-modify-version-controlled-content", "")
	}},
	{name: "put-version", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		version, _, err := f.makeVC(ctx, t, target, false)
		if err != nil {
			return err
		}
		return f.probe(ctx, t, "PUT", version, []byte("must-not-write"), map[string]string{"Content-Type": "text/plain; charset=utf-8"}, "cannot-modify-version", "")
	}},
	{name: "proppatch-checked-in", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		if _, _, err := f.makeVC(ctx, t, target, false); err != nil {
			return err
		}
		if err := f.skipIfAutoAllows(ctx, t, target, "proppatch-checked-in"); err != nil {
			return err
		}
		return f.probe(ctx, t, "PROPPATCH", target, strictWrongStateColorProperty("red"), nil, "cannot-modify-version-controlled-property", "color")
	}},
	{name: "proppatch-version", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		version, _, err := f.makeVC(ctx, t, target, false)
		if err != nil {
			return err
		}
		return f.probe(ctx, t, "PROPPATCH", version, strictWrongStateColorProperty("red"), nil, "cannot-modify-version", "color")
	}},
	{name: "proppatch-protected", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		version, _, err := f.makeVC(ctx, t, target, false)
		if err != nil {
			return err
		}
		return f.probe(ctx, t, "PROPPATCH", target, strictWrongStateCheckedInProperty(version), nil, "cannot-modify-protected-property", "checked-in")
	}},
	{name: "move-version", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		version, _, err := f.makeVC(ctx, t, target, false)
		if err != nil {
			return err
		}
		destination := strictWrongStateChild(f.root, "moved.txt")
		strictWrongStateTrackDestination(t, f.state, destination)
		header, err := strictWrongStateDestination(t, destination)
		if err != nil {
			return err
		}
		return f.probe(ctx, t, "MOVE", version, nil, map[string]string{"Destination": header, "Overwrite": "F"}, "cannot-rename-version", "", destination)
	}},
	{name: "checkout-plain", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "plain", "blue")
		if err != nil {
			return err
		}
		if _, err := strictWrongStatePreflight(ctx, t, target, "19c.9 checkout-plain"); err != nil {
			return err
		}
		return f.probe(ctx, t, "CHECKOUT", target, nil, nil, "must-be-checked-in", "")
	}},
	{name: "checkout-checked-out", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		if _, _, err := f.makeVC(ctx, t, target, false); err != nil {
			return err
		}
		if _, err := f.checkout(ctx, t, target); err != nil {
			return err
		}
		return f.probe(ctx, t, "CHECKOUT", target, nil, nil, "must-be-checked-in", "")
	}},
	{name: "checkin-plain", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "plain", "blue")
		if err != nil {
			return err
		}
		if _, err := strictWrongStatePreflight(ctx, t, target, "19c.9 checkin-plain"); err != nil {
			return err
		}
		return f.probe(ctx, t, "CHECKIN", target, nil, nil, "must-be-checked-out", "")
	}},
	{name: "checkin-checked-in", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		if _, _, err := f.makeVC(ctx, t, target, false); err != nil {
			return err
		}
		return f.probe(ctx, t, "CHECKIN", target, nil, nil, "must-be-checked-out", "")
	}},
	{name: "uncheckout-plain", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "plain", "blue")
		if err != nil {
			return err
		}
		if _, err := strictWrongStatePreflight(ctx, t, target, "19c.9 uncheckout-plain"); err != nil {
			return err
		}
		return f.probe(ctx, t, "UNCHECKOUT", target, nil, nil, "must-be-checked-out-version-controlled-resource", "")
	}},
	{name: "uncheckout-checked-in", run: func(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
		target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
		if err != nil {
			return err
		}
		if _, _, err := f.makeVC(ctx, t, target, false); err != nil {
			return err
		}
		return f.probe(ctx, t, "UNCHECKOUT", target, nil, nil, "must-be-checked-out-version-controlled-resource", "")
	}},
	{name: "delete-version", run: strictWrongStateDeleteVersion},
	{name: "checkin-non-tree", run: strictWrongStateCheckinNonTree},
	{name: "unlock-non-tree", run: strictWrongStateUnlockNonTree},
	{name: "collection-checkout-checked-out", run: strictWrongStateCollectionCheckoutCheckedOut},
	{name: "collection-checkin-checked-in", run: strictWrongStateCollectionCheckinCheckedIn},
	{name: "collection-uncheckout-checked-in", run: strictWrongStateCollectionUncheckoutCheckedIn},
	{name: "collection-delete-checked-in-parent", run: strictWrongStateCollectionDeleteParent},
	{name: "collection-move-source-checked-in-parent", run: strictWrongStateCollectionMoveSourceParent},
	{name: "collection-move-destination-checked-in-parent", run: strictWrongStateCollectionMoveDestinationParent},
	{name: "collection-version-control-checked-in-parent", run: strictWrongStateCollectionVersionControlParent},
	{name: "collection-copy-collection-version", run: strictWrongStateCollectionCopyVersion},
}

func strictWrongStateDeleteVersion(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
	if err != nil {
		return err
	}
	oldest, history, err := f.makeVC(ctx, t, target, false)
	if err != nil {
		return err
	}
	middle, err := f.checkin(ctx, t, target, "v2")
	if err != nil {
		return err
	}
	latest, err := f.checkin(ctx, t, target, "v3")
	if err != nil {
		return err
	}
	label := "19c.9 delete-version"
	before, err := f.capture(ctx, t, true, label+" before")
	if err != nil {
		return err
	}
	response, err := t.Client.Do(ctx, client.Request{Method: http.MethodDelete, Path: middle, NoRedirect: true})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label, response)
	if response.Status == http.StatusForbidden || response.Status == http.StatusConflict {
		responseErr := strictWrongStateTopLevelError(response, "no-version-delete")
		after, err := f.capture(ctx, t, false, label+" rejected readback")
		if err != nil {
			return err
		}
		if err := strictWrongStateCompare(before, after); err != nil {
			return err
		}
		return responseErr
	}
	if response.Status < 200 || response.Status >= 300 {
		return fmt.Errorf("DELETE version returned HTTP %d, want 403/409 or a recorded 2xx", response.Status)
	}
	t.Notef("19c.9 delete-version server accepted optional deletion with HTTP %d; verifying predecessor repair", response.Status)
	if err := strictWrongStateExpectAbsent(ctx, t, middle, label); err != nil {
		return err
	}
	specs := make([]strictWrongStateResourceSpec, 0, len(f.resources)-1)
	for _, spec := range f.resources {
		if spec.path != middle {
			specs = append(specs, spec)
		}
	}
	original := f.resources
	f.resources = specs
	after, err := f.capture(ctx, t, false, label+" accepted readback")
	f.resources = original
	if err != nil {
		return err
	}
	for path, left := range before {
		if path == oldest || path == middle || path == latest || path == history {
			continue
		}
		if !reflect.DeepEqual(left, after[path]) {
			return fmt.Errorf("unrelated snapshot resource %s changed", path)
		}
	}
	if err := strictWrongStateExpectHrefs(ctx, t, latest, label+" latest predecessors", "predecessor-set", oldest); err != nil {
		return err
	}
	if err := strictWrongStateExpectHrefs(ctx, t, oldest, label+" oldest successors", "successor-set", latest); err != nil {
		return err
	}
	if err := strictWrongStateExpectHrefs(ctx, t, history, label+" history versions", "version-set", oldest, latest); err != nil {
		return err
	}
	historyResource, err := strictVersionLifecycleRead(ctx, t, history, label+" history root", "root-version")
	if err != nil {
		return err
	}
	root, err := strictVersionLifecycleHref(t.Client, historyResource, "root-version")
	if err != nil {
		return err
	}
	if root != oldest {
		return fmt.Errorf("root-version = %s, want %s", root, oldest)
	}
	targetResource, err := strictVersionLifecycleRead(ctx, t, target, label+" target checked-in", "checked-in")
	if err != nil {
		return err
	}
	checkedIn, err := strictVersionLifecycleHref(t.Client, targetResource, "checked-in")
	if err != nil {
		return err
	}
	if checkedIn != latest {
		return fmt.Errorf("checked-in = %s, want %s", checkedIn, latest)
	}
	if err := strictACEvaluationExpectGET(ctx, t, oldest, []byte("v1"), true, label+" oldest content"); err != nil {
		return err
	}
	return strictACEvaluationExpectGET(ctx, t, latest, []byte("v3"), true, label+" latest content")
}

func strictWrongStateCheckinNonTree(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
	if err != nil {
		return err
	}
	if _, _, err := f.makeVC(ctx, t, target, false); err != nil {
		return err
	}
	other, err := f.addFile(ctx, t, "other.txt", "other", "purple")
	if err != nil {
		return err
	}
	otherVersion, _, err := f.makeVC(ctx, t, other, false)
	if err != nil {
		return err
	}
	if _, err := f.checkout(ctx, t, target); err != nil {
		return err
	}
	label := "19c.9 checkin-non-tree predecessor setup"
	if err := f.patchSetup(ctx, t, target, strictWrongStatePredecessorProperty(otherVersion), strictWrongStatePropertyKey{space: davNamespace, local: "predecessor-set"}, nil, label); err != nil {
		return err
	}
	if err := strictWrongStateExpectHrefs(ctx, t, target, label+" readback", "predecessor-set", otherVersion); err != nil {
		return err
	}
	return f.probe(ctx, t, "CHECKIN", target, nil, nil, "version-history-is-tree", "")
}

func strictWrongStateUnlockNonTree(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	target, err := f.addFile(ctx, t, "target.txt", "v1", "blue")
	if err != nil {
		return err
	}
	oldest, _, err := f.makeVC(ctx, t, target, false)
	if err != nil {
		return err
	}
	other, err := f.addFile(ctx, t, "other.txt", "other", "purple")
	if err != nil {
		return err
	}
	otherVersion, _, err := f.makeVC(ctx, t, other, false)
	if err != nil {
		return err
	}
	if _, err := strictWrongStatePreflight(ctx, t, target, "19c.9 unlock-non-tree", "2"); err != nil {
		return err
	}
	label := "19c.9 unlock-non-tree auto-version setup"
	if err := f.patchSetup(ctx, t, target, strictWrongStateAutoProperty("locked-checkout"), strictWrongStatePropertyKey{space: davNamespace, local: "auto-version"}, nil, label); err != nil {
		return err
	}
	auto, err := strictWrongStateAutoVersion(ctx, t, target, label+" readback")
	if err != nil {
		return err
	}
	if auto != "locked-checkout" {
		return fmt.Errorf("DAV:auto-version = %q, want locked-checkout", auto)
	}
	lockLabel := "19c.9 unlock-non-tree LOCK setup"
	beforeLock, err := f.capture(ctx, t, true, lockLabel+" before")
	if err != nil {
		return err
	}
	lockResponse, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", strings.TrimPrefix(target, "/"), dav.LockBody("caldavtest", 300), map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, lockLabel, lockResponse)
	if lockResponse.Status != http.StatusOK {
		if lockResponse.Status >= 400 && lockResponse.Status < 500 || lockResponse.Status == http.StatusNotImplemented {
			after, err := f.capture(ctx, t, false, lockLabel+" refused readback")
			if err != nil {
				return err
			}
			if err := strictWrongStateCompare(beforeLock, after); err != nil {
				return err
			}
			return strictACEvaluationSkipf("%s was refused with HTTP %d and left state unchanged", lockLabel, lockResponse.Status)
		}
		return fmt.Errorf("LOCK setup returned HTTP %d, want 200", lockResponse.Status)
	}
	token := strictClass2HeaderToken(lockResponse.Headers.Get("Lock-Token"))
	if token == "" {
		return fmt.Errorf("LOCK setup omitted Lock-Token")
	}
	f.state.locks = append(f.state.locks, strictWrongStateLock{path: target, token: token})
	actives, ok := strictClass2ResponseActives(t, "19c.9 unlock-non-tree LOCK setup", lockResponse)
	if !ok || len(actives) != 1 || actives[0].token != token || !actives[0].write || actives[0].scope != "exclusive" || actives[0].depth != "0" {
		return fmt.Errorf("LOCK setup returned an invalid activelock")
	}
	ifHeader := "<" + target + "> (<" + token + ">)"
	putLabel := "19c.9 unlock-non-tree locked PUT setup"
	beforePut, err := f.capture(ctx, t, true, putLabel+" before")
	if err != nil {
		return err
	}
	put, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", strings.TrimPrefix(target, "/"), []byte("locked-v2"), map[string]string{"Content-Type": "text/plain; charset=utf-8", "If": ifHeader})
	if err != nil {
		return err
	}
	strictNoteStatus(t, putLabel, put)
	if put.Status < 200 || put.Status >= 300 {
		if put.Status >= 400 && put.Status < 500 || put.Status == http.StatusNotImplemented {
			after, err := f.capture(ctx, t, false, putLabel+" refused readback")
			if err != nil {
				return err
			}
			if err := strictWrongStateCompare(beforePut, after); err != nil {
				return err
			}
			return strictACEvaluationSkipf("%s was refused with HTTP %d and left state unchanged", putLabel, put.Status)
		}
		return fmt.Errorf("locked PUT setup returned HTTP %d, want 2xx", put.Status)
	}
	checkedOutResource, err := strictVersionLifecycleRead(ctx, t, target, "19c.9 unlock-non-tree checked-out setup", "checked-in", "checked-out", "predecessor-set")
	if err != nil {
		return err
	}
	if err := strictVersionLifecycleAbsent(checkedOutResource, "checked-in"); err != nil {
		return err
	}
	checkedOut, err := strictVersionLifecycleHref(t.Client, checkedOutResource, "checked-out")
	if err != nil {
		return err
	}
	if checkedOut != oldest {
		return fmt.Errorf("checked-out = %s, want %s", checkedOut, oldest)
	}
	predecessorLabel := "19c.9 unlock-non-tree predecessor setup"
	if err := f.patchSetup(ctx, t, target, strictWrongStatePredecessorProperty(otherVersion), strictWrongStatePropertyKey{space: davNamespace, local: "predecessor-set"}, map[string]string{"If": ifHeader}, predecessorLabel); err != nil {
		return err
	}
	f.state.locks[len(f.state.locks)-1].predecessor = []string{oldest}
	f.state.locks[len(f.state.locks)-1].restorePredecessor = true
	if err := strictWrongStateExpectHrefs(ctx, t, target, predecessorLabel+" readback", "predecessor-set", otherVersion); err != nil {
		return err
	}
	return f.probe(ctx, t, "UNLOCK", target, nil, map[string]string{"Lock-Token": "<" + token + ">"}, "version-history-is-tree", "")
}

func strictWrongStateCollectionParent(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture, withChild bool) (string, string, string, string, error) {
	parent, err := f.addCollection(ctx, t, "parent")
	if err != nil {
		return "", "", "", "", err
	}
	child := ""
	if withChild {
		child, err = f.addFile(ctx, t, "parent/child.txt", "child", "purple")
		if err != nil {
			return "", "", "", "", err
		}
		if _, _, err := f.makeVC(ctx, t, child, false); err != nil {
			return "", "", "", "", err
		}
	}
	version, history, err := f.makeVC(ctx, t, parent, true)
	if err != nil {
		return "", "", "", "", err
	}
	return parent, child, version, history, nil
}

func strictWrongStateCollectionCheckoutCheckedOut(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	parent, _, _, _, err := strictWrongStateCollectionParent(ctx, t, f, false)
	if err != nil {
		return err
	}
	if _, err := f.checkout(ctx, t, parent); err != nil {
		return err
	}
	return f.probe(ctx, t, "CHECKOUT", parent, nil, nil, "must-be-checked-in", "")
}

func strictWrongStateCollectionCheckinCheckedIn(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	parent, _, _, _, err := strictWrongStateCollectionParent(ctx, t, f, false)
	if err != nil {
		return err
	}
	return f.probe(ctx, t, "CHECKIN", parent, nil, nil, "must-be-checked-out", "")
}

func strictWrongStateCollectionUncheckoutCheckedIn(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	parent, _, _, _, err := strictWrongStateCollectionParent(ctx, t, f, false)
	if err != nil {
		return err
	}
	return f.probe(ctx, t, "UNCHECKOUT", parent, nil, nil, "must-be-checked-out-version-controlled-resource", "")
}

func strictWrongStateCollectionDeleteParent(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	parent, child, _, _, err := strictWrongStateCollectionParent(ctx, t, f, true)
	if err != nil {
		return err
	}
	if err := f.skipIfAutoAllows(ctx, t, parent, "collection-delete-checked-in-parent"); err != nil {
		return err
	}
	return f.probe(ctx, t, "DELETE", child, nil, nil, "cannot-modify-checked-in-parent", "")
}

func strictWrongStateCollectionMoveSourceParent(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	parent, child, _, _, err := strictWrongStateCollectionParent(ctx, t, f, true)
	if err != nil {
		return err
	}
	if err := f.skipIfAutoAllows(ctx, t, parent, "collection-move-source-checked-in-parent"); err != nil {
		return err
	}
	destination := strictWrongStateChild(f.root, "moved.txt")
	strictWrongStateTrackDestination(t, f.state, destination)
	header, err := strictWrongStateDestination(t, destination)
	if err != nil {
		return err
	}
	return f.probe(ctx, t, "MOVE", child, nil, map[string]string{"Destination": header, "Overwrite": "F"}, "cannot-modify-checked-in-parent", "", destination)
}

func strictWrongStateCollectionMoveDestinationParent(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	parent, _, _, _, err := strictWrongStateCollectionParent(ctx, t, f, false)
	if err != nil {
		return err
	}
	source, err := f.addFile(ctx, t, "source.txt", "source", "purple")
	if err != nil {
		return err
	}
	if _, _, err := f.makeVC(ctx, t, source, false); err != nil {
		return err
	}
	if err := f.skipIfAutoAllows(ctx, t, parent, "collection-move-destination-checked-in-parent"); err != nil {
		return err
	}
	destination := strictWrongStateChild(parent, "moved.txt")
	strictWrongStateTrackDestination(t, f.state, destination)
	header, err := strictWrongStateDestination(t, destination)
	if err != nil {
		return err
	}
	return f.probe(ctx, t, "MOVE", source, nil, map[string]string{"Destination": header, "Overwrite": "F"}, "cannot-modify-destination-checked-in-parent", "", destination)
}

func strictWrongStateCollectionVersionControlParent(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	parent, _, _, _, err := strictWrongStateCollectionParent(ctx, t, f, false)
	if err != nil {
		return err
	}
	child, err := f.addFile(ctx, t, "parent/plain.txt", "plain", "purple")
	if err != nil {
		return err
	}
	if err := f.skipIfAutoAllows(ctx, t, parent, "collection-version-control-checked-in-parent"); err != nil {
		return err
	}
	return f.probe(ctx, t, "VERSION-CONTROL", child, nil, nil, "cannot-modify-checked-in-parent", "")
}

func strictWrongStateCollectionCopyVersion(ctx context.Context, t *harness.T, f *strictVersionWrongStateFixture) error {
	_, _, version, _, err := strictWrongStateCollectionParent(ctx, t, f, false)
	if err != nil {
		return err
	}
	destination := strictWrongStateChild(f.root, "copied.txt")
	strictWrongStateTrackDestination(t, f.state, destination)
	header, err := strictWrongStateDestination(t, destination)
	if err != nil {
		return err
	}
	return f.probe(ctx, t, "COPY", version, nil, map[string]string{"Destination": header, "Depth": "0", "Overwrite": "F"}, "cannot-copy-collection-version", "", destination)
}
