package groups

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/discovery"
	"caldavtest/internal/harness"
)

const strictQuotaMethodCaseID = "19g.2-quota-method-rollback-matrix"
const strictQuotaMethodMaximumBody = 8 << 20

type strictQuotaMethodResult int

const (
	strictQuotaMethodFailure strictQuotaMethodResult = iota
	strictQuotaMethodReduced
	strictQuotaMethodSuccess
)

type strictQuotaMethodState struct {
	base      *strictHeaderRunState
	completed int
	reduced   int
}

type strictQuotaMethodFixture struct {
	name        string
	header      strictHeaderFixture
	addedPath   string
	source      string
	destination string
}

type strictQuotaMethodSnapshot struct {
	header strictHeaderSnapshot
	quota  strictQuotaAccountingSnapshot
	added  strictLivePropertyValue
}

func strictQuotaMethodProfiles() []string {
	return []string{"put-create", "put-overwrite", "proppatch", "mkcol", "copy-resource", "move-resource", "copy-collection", "move-collection"}
}

func strictQuotaMethodNewFixture(name string) *strictQuotaMethodFixture {
	return &strictQuotaMethodFixture{
		name: name,
		header: strictHeaderFixture{
			bodyPaths:     map[string]bool{},
			existing:      map[string]bool{},
			destinationOf: map[string]string{},
		},
	}
}

func strictQuotaMethodTrack(state *strictQuotaMethodState, path string) {
	state.base.generated = append(state.base.generated, path)
	state.base.t.Fixtures.Track(path)
}

func strictQuotaMethodTrackFixture(state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, collections, files []string) {
	for _, path := range collections {
		fixture.header.paths = append(fixture.header.paths, path)
		fixture.header.collections = append(fixture.header.collections, path)
		strictQuotaMethodTrack(state, path)
	}
	for _, path := range files {
		fixture.header.paths = append(fixture.header.paths, path)
		fixture.header.bodyPaths[path] = true
		strictQuotaMethodTrack(state, path)
	}
}

func strictQuotaMethodAddedProperty(ctx context.Context, t *harness.T, path string) (strictLivePropertyValue, error) {
	var zero strictLivePropertyValue
	if path == "" {
		return zero, nil
	}
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<X:added xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return zero, err
	}
	if response.Status == http.StatusNotFound {
		zero.Status = http.StatusNotFound
		return zero, nil
	}
	if response.Status != http.StatusMultiStatus {
		return zero, fmt.Errorf("PROPFIND added property %s returned HTTP %d", path, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		return zero, err
	}
	resource := strictXMLResponse(root, path)
	if resource == nil {
		return zero, fmt.Errorf("PROPFIND added property %s omitted its response", path)
	}
	return strictLiveProperty(resource, testNamespace, "added"), nil
}

func strictQuotaMethodCapture(ctx context.Context, state *strictQuotaMethodState, fixture *strictQuotaMethodFixture, label string) (strictQuotaMethodSnapshot, error) {
	var snapshot strictQuotaMethodSnapshot
	header, err := strictHeaderCapture(ctx, state.base.t, &fixture.header)
	if err != nil {
		return snapshot, err
	}
	quota, err := strictQuotaAccountingRead(ctx, state.base.t, state.base.root, label+" quota")
	if err != nil {
		return snapshot, err
	}
	added, err := strictQuotaMethodAddedProperty(ctx, state.base.t, fixture.addedPath)
	if err != nil {
		return snapshot, err
	}
	return strictQuotaMethodSnapshot{header: header, quota: quota, added: added}, nil
}

func strictQuotaMethodDiff(before, after strictQuotaMethodSnapshot, addedPath string) []string {
	differences := strictHeaderDiff(before.header, after.header)
	if addedPath != "" && !reflect.DeepEqual(before.added, after.added) {
		differences = append(differences, addedPath+" added-property")
	}
	return differences
}

func strictQuotaMethodCheckAllocation(t *harness.T, label string, before, after strictQuotaAccountingSnapshot) bool {
	if before.available == nil {
		t.Notef("reduced coverage: %s has no quota-available-bytes allocation check", label)
		return true
	}
	allocation := new(big.Int).Add(before.used, before.available)
	if after.used.Cmp(allocation) > 0 {
		t.Errorf("%s: quota used %s exceeds previous allocation %s", label, after.used, allocation)
		return false
	}
	if (before.available == nil) != (after.available == nil) {
		t.Notef("%s: quota-available-bytes presence changed", label)
	}
	return true
}

func strictQuotaMethodCandidateSize(snapshot strictQuotaMethodSnapshot, minimum int) (int, string) {
	available := snapshot.quota.available
	if available == nil {
		return 0, "quota-available-bytes is omitted"
	}
	if !available.IsUint64() || available.Uint64() >= strictQuotaMethodMaximumBody {
		return 0, "available quota exceeds the bounded 8 MiB candidate limit"
	}
	size := int(available.Uint64()) + 1
	if size < minimum {
		return 0, "available quota is too small for the method candidate"
	}
	return size, ""
}

func strictQuotaMethodResponseNote(t *harness.T, label string, response *client.Response) {
	strictNoteStatus(t, label, response)
	if response.Status >= 400 && response.Status < 600 && response.Status != http.StatusInsufficientStorage {
		t.Notef("SHOULD: %s returned HTTP %d instead of 507", label, response.Status)
	}
	if response.Status != http.StatusInsufficientStorage && len(response.Body) == 0 {
		return
	}
	if len(response.Body) == 0 {
		t.Notef("SHOULD: %s returned 507 without an XML error body", label)
		return
	}
	found, err := strictHasXMLElement(response.Body, davNamespace, "quota-not-exceeded")
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return
	}
	if response.Status == http.StatusInsufficientStorage && !found {
		t.Notef("SHOULD: %s returned 507 without DAV:quota-not-exceeded", label)
	}
}

func strictQuotaMethodRejection(status int) bool {
	return status >= 400 && status < 600
}

func strictQuotaMethodCleanupGenerated(ctx context.Context, base *strictHeaderRunState) error {
	paths := append([]string(nil), base.generated...)
	if len(paths) == 0 {
		return nil
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	var errs []error
	for _, path := range paths {
		if err := strictHeaderDelete(ctx, base, path); err != nil {
			errs = append(errs, err)
		}
	}
	for _, path := range paths {
		if err := strictHeaderCleanupAbsent(ctx, base, path); err != nil {
			errs = append(errs, err)
		}
	}
	fixture := &strictHeaderFixture{paths: base.baselinePaths, collections: base.baselineCols, bodyPaths: base.baselineBodies}
	current, err := strictHeaderCapture(ctx, base.t, fixture)
	if err != nil {
		errs = append(errs, err)
	} else if differences := strictHeaderDiff(base.baseline, current); len(differences) != 0 {
		if len(errs) == 0 {
			base.t.Errorf("profile cleanup changed baseline: %s", strings.Join(differences, "; "))
		}
		errs = append(errs, fmt.Errorf("profile cleanup changed baseline: %s", strings.Join(differences, "; ")))
	}
	if len(errs) == 0 {
		base.generated = nil
	}
	return errors.Join(errs...)
}

func strictQuotaMethodPresence(ctx context.Context, t *harness.T, path string) (bool, error) {
	get, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return false, err
	}
	probe, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return false, err
	}
	absent := probe.Status == http.StatusNotFound && (get.Status == http.StatusNotFound || get.Status == http.StatusMethodNotAllowed)
	return !absent, nil
}

func strictQuotaMethodRunProfiles(ctx context.Context, t *harness.T, selected map[string]bool) (runErr error) {
	base := &strictHeaderRunState{t: t, root: davCol(t, "col-19g-2")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictQuotaMethodState{base: base}
	defer func() {
		runErr = errors.Join(runErr, strictHeaderCleanup(ctx, base))
	}()
	if err := t.Fixtures.MKCOL(ctx, base.root); err != nil {
		exists, checkErr := strictQuotaMethodPresence(ctx, t, base.root)
		if checkErr != nil {
			return errors.Join(err, checkErr)
		}
		if exists {
			base.rootCreated = true
			t.Fixtures.Track(base.root)
			t.Errorf("root MKCOL refusal created or mutated %s", base.root)
		}
		return err
	}
	base.rootCreated = true
	if err := putText(ctx, t, base.sentinel, "unrelated-sentinel"); err != nil {
		exists, checkErr := strictQuotaMethodPresence(ctx, t, base.sentinel)
		if checkErr != nil {
			return errors.Join(err, checkErr)
		}
		if exists {
			t.Fixtures.Track(base.sentinel)
			base.generated = append(base.generated, base.sentinel)
			t.Errorf("sentinel PUT refusal created or mutated %s", base.sentinel)
		}
		return err
	}
	base.sentinelCreated = true
	base.baselinePaths = []string{base.root, base.sentinel}
	base.baselineCols = []string{base.root}
	base.baselineBodies = map[string]bool{base.sentinel: true}
	baselineFixture := &strictHeaderFixture{paths: base.baselinePaths, collections: base.baselineCols, bodyPaths: base.baselineBodies}
	sentinelFixture := strictQuotaMethodNewFixture("sentinel")
	sentinelFixture.header = *baselineFixture
	before, err := strictQuotaMethodCapture(ctx, state, sentinelFixture, "sentinel control before")
	if err != nil {
		return err
	}
	result, after, err := strictQuotaMethodSetMarkerControl(ctx, state, sentinelFixture, before, base.sentinel, "unrelated-sentinel")
	if err != nil {
		return err
	}
	if result == strictQuotaMethodFailure {
		return fmt.Errorf("sentinel property control failed")
	}
	if result == strictQuotaMethodReduced {
		return harness.NotApplicablef("19g.2 sentinel dead-property control was refused")
	}
	base.baseline = after.header
	base.baselineReady = true
	for _, name := range strictQuotaMethodProfiles() {
		if selected != nil && !selected[name] {
			continue
		}
		fixture := strictQuotaMethodNewFixture(name)
		var result strictQuotaMethodResult
		switch name {
		case "put-create":
			result, err = strictQuotaMethodPutCreate(ctx, state, fixture)
		case "put-overwrite":
			result, err = strictQuotaMethodPutOverwrite(ctx, state, fixture)
		case "proppatch":
			result, err = strictQuotaMethodProppatch(ctx, state, fixture)
		case "mkcol":
			result, err = strictQuotaMethodMKCOL(ctx, state, fixture)
		case "copy-resource":
			result, err = strictQuotaMethodResourceCopyMove(ctx, state, fixture, "COPY")
		case "move-resource":
			result, err = strictQuotaMethodResourceCopyMove(ctx, state, fixture, "MOVE")
		case "copy-collection":
			result, err = strictQuotaMethodCollectionCopyMove(ctx, state, fixture, "COPY")
		case "move-collection":
			result, err = strictQuotaMethodCollectionCopyMove(ctx, state, fixture, "MOVE")
		}
		err = errors.Join(err, strictQuotaMethodCleanupGenerated(ctx, base))
		if err != nil {
			return err
		}
		switch result {
		case strictQuotaMethodSuccess:
			state.completed++
		case strictQuotaMethodReduced:
			state.reduced++
			t.Notef("reduced coverage: %s did not establish a conclusive quota candidate", name)
		case strictQuotaMethodFailure:
			return fmt.Errorf("%s quota method profile failed", name)
		}
	}
	if state.completed == 0 {
		return harness.NotApplicablef("19g.2 no conclusive bounded quota method candidate could be exercised")
	}
	t.Notef("19g.2 verified %d conclusive method profiles and reduced %d inconclusive profiles", state.completed, state.reduced)
	return nil
}

func strictQuotaMethodRun(ctx context.Context, t *harness.T) error {
	return strictQuotaMethodRunProfiles(ctx, t, nil)
}

func registerStrictQuotaMethod(r *harness.Runner) {
	r.Register(harness.Group{
		Name: "strict-quota-method",
		Cases: []harness.Case{
			{
				ID: strictQuotaMethodCaseID, Group: "strict-quota-method", Kind: harness.Negative,
				Requires: []string{"quota"}, RequiresFunc: func(features *discovery.Features) bool { return features.HasQuota },
				Run: strictQuotaMethodRun,
			},
		},
	})
}
