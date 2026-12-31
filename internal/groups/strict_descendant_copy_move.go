package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictDescendantCopyMoveCaseID = "19b.22-copy-move-locked-descendant-multistatus"

type strictDescendantResult int

const (
	strictDescendantSuccess strictDescendantResult = iota
	strictDescendantReduced
	strictDescendantFailure
)

type strictDescendantRel struct {
	suffix          string
	collection      bool
	body            bool
	destinationOnly bool
}

var strictDescendantRels = []strictDescendantRel{
	{suffix: "", collection: true},
	{suffix: "/root.txt", body: true},
	{suffix: "/failed", collection: true},
	{suffix: "/failed/nested.txt", body: true},
	{suffix: "/failed/source-only.txt", body: true},
	{suffix: "/failed/deeper", collection: true},
	{suffix: "/failed/deeper/leaf.txt", body: true},
	{suffix: "/failed/dest-only.txt", body: true, destinationOnly: true},
	{suffix: "/independent", collection: true},
	{suffix: "/independent/nested.txt", body: true},
	{suffix: "/independent/deeper", collection: true},
	{suffix: "/independent/deeper/leaf.txt", body: true},
}

type strictDescendantState struct {
	base          *strictAlreadyRunState
	known         map[string]bool
	locks         map[string]map[string]bool
	lockCreations int
	scenarios     int
}

type strictDescendantFixture struct {
	label       string
	method      string
	lockSide    string
	source      string
	destination string
	lockPath    string
	token       string
	header      strictHeaderFixture
	before      strictHeaderSnapshot
}

func strictDescendantTrack(state *strictDescendantState, path string) {
	if state.known[path] {
		return
	}
	state.known[path] = true
	state.base.generated = append(state.base.generated, path)
	state.base.t.Fixtures.Track(path)
}

func strictDescendantCreateCollection(ctx context.Context, state *strictDescendantState, path string) (strictDescendantResult, error) {
	t := state.base.t
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", path, nil, nil)
	if err != nil {
		return strictDescendantFailure, err
	}
	if response.Status != http.StatusCreated {
		switch response.Status {
		case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
			t.Notef("reduced coverage: MKCOL %s returned HTTP %d", path, response.Status)
			return strictDescendantReduced, nil
		default:
			t.Errorf("MKCOL %s returned HTTP %d, want 201", path, response.Status)
			return strictDescendantFailure, nil
		}
	}
	strictDescendantTrack(state, path)
	return strictDescendantSuccess, nil
}

func strictDescendantCreateFile(ctx context.Context, state *strictDescendantState, path, body string) (strictDescendantResult, error) {
	t := state.base.t
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return strictDescendantFailure, err
	}
	if response.Status != http.StatusCreated {
		switch response.Status {
		case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusNotImplemented:
			t.Notef("reduced coverage: PUT %s returned HTTP %d", path, response.Status)
			return strictDescendantReduced, nil
		default:
			t.Errorf("PUT %s returned HTTP %d, want 201", path, response.Status)
			return strictDescendantFailure, nil
		}
	}
	strictDescendantTrack(state, path)
	return strictDescendantSuccess, nil
}

func strictDescendantTrackLock(state *strictDescendantState, path, token string) {
	if token == "" {
		return
	}
	if state.locks[path] == nil {
		state.locks[path] = map[string]bool{}
	}
	state.locks[path][token] = true
}

func strictDescendantLock(ctx context.Context, state *strictDescendantState, path string) (string, strictDescendantResult, error) {
	t := state.base.t
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", path, dav.LockBody("caldavtest", 300), map[string]string{"Depth": "infinity", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return "", strictDescendantFailure, err
	}
	strictDescendantTrackLock(state, path, strictUnmappedResponseToken(response))
	if response.Status != http.StatusOK {
		switch response.Status {
		case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusLocked, http.StatusNotImplemented:
			t.Notef("reduced coverage: LOCK %s returned HTTP %d", path, response.Status)
			return "", strictDescendantReduced, nil
		default:
			t.Errorf("LOCK %s returned HTTP %d, want 200", path, response.Status)
			return "", strictDescendantFailure, nil
		}
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	actives, ok := strictClass2ResponseActives(t, "19b.22 LOCK "+path, response)
	if !ok {
		return "", strictDescendantFailure, nil
	}
	if token == "" || len(actives) != 1 || actives[0].token != token || !actives[0].write || actives[0].scope != "exclusive" || actives[0].depth != "infinity" {
		t.Errorf("19b.22 LOCK %s returned inconsistent token/write/scope/depth", path)
		return "", strictDescendantFailure, nil
	}
	strictDescendantTrackLock(state, path, token)
	state.lockCreations++
	return token, strictDescendantSuccess, nil
}

func strictDescendantNewFixture(state *strictDescendantState, label, method, lockSide string) *strictDescendantFixture {
	base := state.base.root + "/" + label
	fixture := &strictDescendantFixture{label: label, method: method, lockSide: lockSide, source: base + "/source", destination: base + "/destination"}
	fixture.header.col = base
	fixture.header.source = fixture.source
	fixture.header.destination = fixture.destination
	fixture.header.bodyPaths = map[string]bool{}
	fixture.header.existing = map[string]bool{}
	for _, side := range []string{"source", "destination"} {
		root := fixture.source
		if side == "destination" {
			root = fixture.destination
		}
		for _, rel := range strictDescendantRels {
			if rel.destinationOnly && side == "source" {
				continue
			}
			path := root + rel.suffix
			fixture.header.paths = append(fixture.header.paths, path)
			if rel.collection {
				fixture.header.collections = append(fixture.header.collections, path)
			}
			if rel.body {
				fixture.header.bodyPaths[path] = true
			}
			if side == "source" && !rel.destinationOnly {
				fixture.header.existing[path] = true
				fixture.header.sourcePaths = append(fixture.header.sourcePaths, path)
			}
			if side == "destination" && lockSide != "source" && (rel.suffix == "" || strings.HasPrefix(rel.suffix, "/failed")) {
				fixture.header.existing[path] = true
			}
		}
	}
	fixture.header.destinationOf = map[string]string{}
	return fixture
}

func strictDescendantSetup(ctx context.Context, state *strictDescendantState, fixture *strictDescendantFixture) (strictDescendantResult, error) {
	for _, rel := range strictDescendantRels {
		if rel.destinationOnly {
			continue
		}
		path := fixture.source + rel.suffix
		body := fixture.label + "-source" + rel.suffix
		var result strictDescendantResult
		var err error
		if rel.collection {
			result, err = strictDescendantCreateCollection(ctx, state, path)
		} else {
			result, err = strictDescendantCreateFile(ctx, state, path, body)
		}
		if err != nil || result != strictDescendantSuccess {
			return result, err
		}
	}
	if fixture.lockSide != "source" {
		for _, rel := range strictDescendantRels {
			if rel.suffix != "" && !strings.HasPrefix(rel.suffix, "/failed") {
				continue
			}
			path := fixture.destination + rel.suffix
			body := fixture.label + "-destination-old" + rel.suffix
			var result strictDescendantResult
			var err error
			if rel.collection {
				result, err = strictDescendantCreateCollection(ctx, state, path)
			} else {
				result, err = strictDescendantCreateFile(ctx, state, path, body)
			}
			if err != nil || result != strictDescendantSuccess {
				return result, err
			}
		}
	}
	for _, path := range []string{fixture.source + "/failed/nested.txt", fixture.source + "/independent/nested.txt"} {
		if !strictSetDeadProperty(ctx, state.base.t, path, "marker", "source-marker") {
			return strictDescendantFailure, fmt.Errorf("set source marker on %s", path)
		}
	}
	if fixture.lockSide != "source" {
		if !strictSetDeadProperty(ctx, state.base.t, fixture.destination+"/failed/nested.txt", "marker", "destination-marker") {
			return strictDescendantFailure, fmt.Errorf("set destination marker")
		}
	}
	before, err := strictHeaderCapture(ctx, state.base.t, &fixture.header)
	if err != nil {
		return strictDescendantFailure, err
	}
	fixture.before = before
	strictHeaderValidateFixture(state.base.t, &fixture.header, before, "19b.22 "+fixture.label+" setup")
	fixture.lockPath = fixture.destination + "/failed"
	if fixture.lockSide == "source" {
		fixture.lockPath = fixture.source + "/failed"
	}
	token, result, err := strictDescendantLock(ctx, state, fixture.lockPath)
	if err != nil || result != strictDescendantSuccess {
		return result, err
	}
	fixture.token = token
	for _, rel := range strictDescendantRels {
		strictDescendantTrack(state, fixture.destination+rel.suffix)
	}
	return strictDescendantSuccess, nil
}

func strictDescendantPaths(fixture *strictDescendantFixture, side, prefix string) []string {
	root := fixture.source
	if side == "destination" {
		root = fixture.destination
	}
	var paths []string
	for _, rel := range strictDescendantRels {
		if rel.destinationOnly && side == "source" {
			continue
		}
		if prefix == "" || rel.suffix == prefix || strings.HasPrefix(rel.suffix, prefix+"/") {
			paths = append(paths, root+rel.suffix)
		}
	}
	return paths
}

func strictDescendantAbsent(state *strictDescendantState, fixture *strictDescendantFixture, after strictHeaderSnapshot, side, prefix string) bool {
	for _, path := range strictDescendantPaths(fixture, side, prefix) {
		node := after.Paths[path]
		if node.PropfindStatus != http.StatusNotFound || fixture.header.bodyPaths[path] && node.GETStatus != http.StatusNotFound {
			state.base.t.Errorf("19b.22 %s expected %s to be absent, got GET %d PROPFIND %d", fixture.label, path, node.GETStatus, node.PropfindStatus)
			return false
		}
	}
	return true
}

func strictDescendantComplete(state *strictDescendantState, fixture *strictDescendantFixture, after strictHeaderSnapshot, prefix string) bool {
	for _, rel := range strictDescendantRels {
		if rel.destinationOnly || prefix != "" && rel.suffix != prefix && !strings.HasPrefix(rel.suffix, prefix+"/") {
			continue
		}
		sourcePath := fixture.source + rel.suffix
		destinationPath := fixture.destination + rel.suffix
		source := fixture.before.Paths[sourcePath]
		destination := after.Paths[destinationPath]
		if source.PropfindStatus != http.StatusMultiStatus || destination.PropfindStatus != http.StatusMultiStatus {
			state.base.t.Errorf("19b.22 %s incomplete independent subtree at %s", fixture.label, destinationPath)
			return false
		}
		if !reflect.DeepEqual(source.ResourceType, destination.ResourceType) {
			state.base.t.Errorf("19b.22 %s independent resourcetype changed at %s", fixture.label, destinationPath)
			return false
		}
		if !reflect.DeepEqual(source.Marker, destination.Marker) {
			if fixture.method == "MOVE" {
				state.base.t.Errorf("19b.22 %s MOVE dead property changed at %s", fixture.label, destinationPath)
				return false
			}
			state.base.t.Notef("SHOULD: %s COPY did not duplicate the dead marker at %s", fixture.label, destinationPath)
		}
		if rel.body {
			if destination.GETStatus != http.StatusOK || destination.Body != source.Body {
				state.base.t.Errorf("19b.22 %s independent body changed at %s", fixture.label, destinationPath)
				return false
			}
			continue
		}
		sourceCollection := strictHrefPath("/" + fixture.source + rel.suffix)
		destinationCollection := strictHrefPath("/" + fixture.destination + rel.suffix)
		expected := make([]string, 0, len(source.Members))
		for _, member := range source.Members {
			path := strictHrefPath(member)
			suffix := strings.TrimPrefix(path, sourceCollection)
			if suffix == path {
				state.base.t.Errorf("19b.22 %s source member %s is outside %s", fixture.label, path, sourceCollection)
				return false
			}
			expected = append(expected, destinationCollection+suffix)
		}
		actual := make([]string, 0, len(destination.Members))
		for _, member := range destination.Members {
			actual = append(actual, strictHrefPath(member))
		}
		sort.Strings(expected)
		sort.Strings(actual)
		if destination.MembersStatus != http.StatusMultiStatus || !reflect.DeepEqual(expected, actual) {
			state.base.t.Errorf("19b.22 %s independent namespace at %s = %v, want %v", fixture.label, destinationCollection, actual, expected)
			return false
		}
	}
	return true
}

func strictDescendantCheckResponse(state *strictDescendantState, fixture *strictDescendantFixture, body []byte) bool {
	t := state.base.t
	root, err := strictParseXML(body)
	if err != nil {
		t.Errorf("19b.22 %s returned malformed multistatus XML: %v", fixture.label, err)
		return false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "multistatus" {
		t.Errorf("19b.22 %s response root is not DAV:multistatus", fixture.label)
		return false
	}
	errorResponses := 0
	for _, response := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(response, davNamespace, "href"))
		status, err := dav.StatusCode(strictXMLText(strictXMLFirst(response, davNamespace, "status")))
		if err != nil {
			t.Errorf("19b.22 %s response %s has invalid status", fixture.label, href)
			return false
		}
		if status == http.StatusCreated || status == http.StatusNoContent {
			t.Notef("SHOULD NOT: %s included success status %d for %s in its 207 response", fixture.label, status, href)
			continue
		}
		if status == http.StatusFailedDependency {
			t.Notef("SHOULD NOT: %s included 424 for %s in its 207 response", fixture.label, href)
			continue
		}
		if status < 400 {
			continue
		}
		errorResponses++
		failedSource := strictSameHref(href, "/"+fixture.source+"/failed")
		failedDestination := strictSameHref(href, "/"+fixture.destination+"/failed")
		if status != http.StatusLocked || !failedSource && !failedDestination {
			t.Errorf("19b.22 %s error response = %s/%d, want failed subtree href with 423", fixture.label, href, status)
			return false
		}
		errorElement := strictXMLFirst(response, davNamespace, "error")
		precondition := strictXMLFirst(errorElement, davNamespace, "lock-token-submitted")
		if precondition == nil {
			t.Notef("SHOULD: %s omitted lock-token-submitted from the 423 response", fixture.label)
		} else {
			hrefs := strictXMLHrefs(precondition)
			matched := false
			for _, candidate := range hrefs {
				matched = matched || strictSameHref(candidate, "/"+fixture.lockPath)
			}
			if !matched {
				t.Errorf("19b.22 %s lock-token-submitted hrefs = %v, want %s", fixture.label, hrefs, fixture.lockPath)
				return false
			}
		}
	}
	if errorResponses != 1 {
		t.Errorf("19b.22 %s returned %d error responses, want exactly one failed-subtree error", fixture.label, errorResponses)
		return false
	}
	return true
}

func strictDescendantExpectLock(ctx context.Context, state *strictDescendantState, fixture *strictDescendantFixture) (strictDescendantResult, error) {
	t := state.base.t
	response, err := t.Fixtures.Request(ctx, "PROPFIND", fixture.lockPath, dav.PropfindBody(false, "<D:lockdiscovery/>"), map[string]string{"Depth": "0"})
	if err != nil {
		return strictDescendantFailure, err
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19b.22 %s lock readback returned HTTP %d", fixture.label, response.Status)
		return strictDescendantFailure, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("19b.22 %s lock readback malformed XML: %v", fixture.label, err)
		return strictDescendantFailure, nil
	}
	resource := strictXMLResponse(root, fixture.lockPath)
	discovery := strictXMLProperty(resource, davNamespace, "lockdiscovery", 200)
	if discovery == nil {
		t.Errorf("19b.22 %s lockdiscovery is missing after the failed operation", fixture.label)
		return strictDescendantFailure, nil
	}
	for _, active := range strictXMLChildren(discovery, davNamespace, "activelock") {
		parsed := strictClass2ParseActive(active)
		if parsed.token == fixture.token {
			return strictDescendantSuccess, nil
		}
	}
	t.Errorf("19b.22 %s original lock token was dropped", fixture.label)
	return strictDescendantFailure, nil
}

func strictDescendantCheckIndependent(ctx context.Context, state *strictDescendantState, fixture *strictDescendantFixture, after strictHeaderSnapshot) (strictDescendantResult, error) {
	if fixture.method == "COPY" {
		if after.Paths[fixture.destination+"/independent"].PropfindStatus == http.StatusNotFound {
			if !strictDescendantAbsent(state, fixture, after, "destination", "/independent") {
				return strictDescendantFailure, nil
			}
		} else if !strictDescendantComplete(state, fixture, after, "/independent") {
			return strictDescendantFailure, nil
		}
		destinationRoot := after.Paths[fixture.destination+"/root.txt"]
		if destinationRoot.PropfindStatus == http.StatusNotFound {
			if destinationRoot.GETStatus != http.StatusNotFound {
				state.base.t.Errorf("19b.22 %s optional root file has inconsistent GET/PROPFIND absence", fixture.label)
				return strictDescendantFailure, nil
			}
			return strictDescendantSuccess, nil
		}
		sourceRoot := fixture.before.Paths[fixture.source+"/root.txt"]
		if destinationRoot.GETStatus != http.StatusOK || destinationRoot.Body != sourceRoot.Body {
			state.base.t.Errorf("19b.22 %s optional root file was partially copied", fixture.label)
			return strictDescendantFailure, nil
		}
		return strictDescendantSuccess, nil
	}
	sourceIndependent := after.Paths[fixture.source+"/independent"].PropfindStatus == http.StatusMultiStatus
	destinationIndependent := after.Paths[fixture.destination+"/independent"].PropfindStatus == http.StatusMultiStatus
	if sourceIndependent == destinationIndependent {
		state.base.t.Errorf("19b.22 %s independent collection was duplicated or lost", fixture.label)
		return strictDescendantFailure, nil
	}
	if sourceIndependent {
		for _, path := range strictDescendantPaths(fixture, "source", "/independent") {
			if !reflect.DeepEqual(fixture.before.Paths[path], after.Paths[path]) {
				state.base.t.Errorf("19b.22 %s rolled-back independent source changed at %s", fixture.label, path)
				return strictDescendantFailure, nil
			}
		}
		if !strictDescendantAbsent(state, fixture, after, "destination", "/independent") {
			return strictDescendantFailure, nil
		}
	} else {
		if !strictDescendantAbsent(state, fixture, after, "source", "/independent") || !strictDescendantComplete(state, fixture, after, "/independent") {
			return strictDescendantFailure, nil
		}
	}
	sourceRoot := after.Paths[fixture.source+"/root.txt"]
	destinationRoot := after.Paths[fixture.destination+"/root.txt"]
	sourceExists := sourceRoot.PropfindStatus == http.StatusMultiStatus
	destinationExists := destinationRoot.PropfindStatus == http.StatusMultiStatus
	if sourceExists == destinationExists {
		state.base.t.Errorf("19b.22 %s root file was duplicated or lost", fixture.label)
		return strictDescendantFailure, nil
	}
	if sourceExists {
		path := fixture.source + "/root.txt"
		if !reflect.DeepEqual(fixture.before.Paths[path], sourceRoot) || destinationRoot.PropfindStatus != http.StatusNotFound || destinationRoot.GETStatus != http.StatusNotFound {
			state.base.t.Errorf("19b.22 %s rolled-back root file changed", fixture.label)
			return strictDescendantFailure, nil
		}
	} else {
		before := fixture.before.Paths[fixture.source+"/root.txt"]
		if sourceRoot.PropfindStatus != http.StatusNotFound || sourceRoot.GETStatus != http.StatusNotFound || destinationRoot.GETStatus != http.StatusOK || destinationRoot.Body != before.Body {
			state.base.t.Errorf("19b.22 %s moved root file is incomplete", fixture.label)
			return strictDescendantFailure, nil
		}
	}
	return strictDescendantSuccess, nil
}

func strictDescendantCheckRootMembers(state *strictDescendantState, fixture *strictDescendantFixture, after strictHeaderSnapshot, side string) bool {
	root := fixture.source
	if side == "destination" {
		root = fixture.destination
	}
	node := after.Paths[root]
	if node.PropfindStatus == http.StatusNotFound {
		return true
	}
	if node.PropfindStatus != http.StatusMultiStatus || node.MembersStatus != http.StatusMultiStatus {
		state.base.t.Errorf("19b.22 %s %s root collection is unreadable", fixture.label, side)
		return false
	}
	normalizedRoot := strictHrefPath("/" + root)
	expected := []string{normalizedRoot}
	for _, child := range []string{"/failed", "/root.txt", "/independent"} {
		if after.Paths[root+child].PropfindStatus == http.StatusMultiStatus {
			expected = append(expected, normalizedRoot+child)
		}
	}
	actual := make([]string, 0, len(node.Members))
	for _, member := range node.Members {
		actual = append(actual, strictHrefPath(member))
	}
	sort.Strings(expected)
	sort.Strings(actual)
	if !reflect.DeepEqual(expected, actual) {
		state.base.t.Errorf("19b.22 %s %s root members = %v, want %v", fixture.label, side, actual, expected)
		return false
	}
	return true
}

func strictDescendantRun(ctx context.Context, state *strictDescendantState, label, method, lockSide string) (strictDescendantResult, error) {
	t := state.base.t
	fixture := strictDescendantNewFixture(state, label, method, lockSide)
	result, err := strictDescendantSetup(ctx, state, fixture)
	if err != nil || result != strictDescendantSuccess {
		return result, err
	}
	overwrite := "T"
	if lockSide == "source" {
		overwrite = "F"
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, method, fixture.source, nil, map[string]string{
		"Destination": t.Client.Root() + "/" + fixture.destination,
		"Overwrite":   overwrite,
		"Depth":       "infinity",
	})
	if err != nil {
		return strictDescendantFailure, err
	}
	state.scenarios++
	strictNoteStatus(t, "19b.22 "+label, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("19b.22 %s returned HTTP %d, want 207", label, response.Status)
		return strictDescendantFailure, nil
	}
	if !strictDescendantCheckResponse(state, fixture, response.Body) {
		return strictDescendantFailure, nil
	}
	after, err := strictHeaderCapture(ctx, t, &fixture.header)
	if err != nil {
		return strictDescendantFailure, err
	}
	for _, side := range []string{"source", "destination"} {
		for _, path := range strictDescendantPaths(fixture, side, "/failed") {
			if !reflect.DeepEqual(fixture.before.Paths[path], after.Paths[path]) {
				t.Errorf("19b.22 %s failed subtree changed at %s", label, path)
				return strictDescendantFailure, nil
			}
		}
	}
	if method == "COPY" {
		for _, path := range fixture.header.sourcePaths {
			if !reflect.DeepEqual(fixture.before.Paths[path], after.Paths[path]) {
				t.Errorf("19b.22 %s COPY source changed at %s", label, path)
				return strictDescendantFailure, nil
			}
		}
	}
	if after.Paths[fixture.source].PropfindStatus != http.StatusMultiStatus {
		t.Errorf("19b.22 %s source collection is missing after partial failure", label)
		return strictDescendantFailure, nil
	}
	result, err = strictDescendantCheckIndependent(ctx, state, fixture, after)
	if err != nil || result != strictDescendantSuccess {
		return result, err
	}
	if lockSide != "source" && after.Paths[fixture.destination].PropfindStatus != http.StatusMultiStatus {
		t.Errorf("19b.22 %s preexisting destination collection is missing", label)
		return strictDescendantFailure, nil
	}
	for _, side := range []string{"source", "destination"} {
		if !strictDescendantCheckRootMembers(state, fixture, after, side) {
			return strictDescendantFailure, nil
		}
	}
	return strictDescendantExpectLock(ctx, state, fixture)
}

func strictDescendantCleanup(ctx context.Context, state *strictDescendantState) error {
	var errs []error
	paths := make([]string, 0, len(state.locks))
	for path := range state.locks {
		paths = append(paths, path)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(paths)))
	for _, path := range paths {
		tokens := make([]string, 0, len(state.locks[path]))
		for token := range state.locks[path] {
			tokens = append(tokens, token)
		}
		sort.Strings(tokens)
		for _, token := range tokens {
			response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			switch response.Status {
			case http.StatusNoContent, http.StatusNotFound, http.StatusConflict, http.StatusPreconditionFailed:
				delete(state.locks[path], token)
			default:
				errs = append(errs, fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", path, response.Status))
			}
		}
	}
	return errors.Join(errors.Join(errs...), strictAlreadyCleanup(ctx, state.base))
}

func runStrictDescendantCopyMove(ctx context.Context, t *harness.T) (runErr error) {
	base := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-22")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictDescendantState{base: base, known: map[string]bool{}, locks: map[string]map[string]bool{}}
	defer func() {
		runErr = errors.Join(runErr, strictDescendantCleanup(ctx, state))
	}()
	if err := t.Fixtures.MKCOL(ctx, base.root); err != nil {
		return err
	}
	base.rootCreated = true
	if err := putText(ctx, t, base.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	base.sentinelCreated = true
	if !strictSetDeadProperty(ctx, t, base.sentinel, "marker", "unrelated-sentinel") {
		return fmt.Errorf("set sentinel marker")
	}
	var err error
	base.baseline, err = strictAlreadyCapture(ctx, t, base.root, base.sentinel)
	if err != nil {
		return err
	}
	options, err := t.Fixtures.Options(ctx, base.root)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "19b.22 parent OPTIONS", options)
	if options.Status < 200 || options.Status >= 300 || !strictHeaderToken(options.Headers, "DAV", "1") || !strictHeaderToken(options.Headers, "DAV", "2") {
		return fmt.Errorf("parent OPTIONS returned HTTP %d with DAV %q, want Class 1 and Class 2: %w", options.Status, options.Headers.Get("DAV"), fixtures.ErrUnsupported)
	}
	for _, scenario := range []struct {
		label    string
		method   string
		lockSide string
	}{
		{label: "copy-destination-lock", method: "COPY", lockSide: "destination"},
		{label: "move-source-lock", method: "MOVE", lockSide: "source"},
		{label: "move-destination-lock", method: "MOVE", lockSide: "destination"},
	} {
		result, err := strictDescendantRun(ctx, state, scenario.label, scenario.method, scenario.lockSide)
		if err != nil {
			return err
		}
		if result == strictDescendantFailure {
			return nil
		}
		if result == strictDescendantReduced {
			if state.scenarios == 0 && state.lockCreations == 0 {
				return fmt.Errorf("no locked-descendant scenario could be exercised at %s: %w", scenario.label, fixtures.ErrUnsupported)
			}
			t.Notef("reduced coverage: %s was not fully exercised", scenario.label)
		}
	}
	if state.scenarios != 3 || state.lockCreations != 3 {
		return fmt.Errorf("incomplete locked-descendant matrix with %d scenarios and %d locks: %w", state.scenarios, state.lockCreations, fixtures.ErrUnsupported)
	}
	t.Notef("completed locked-descendant COPY/MOVE matrix with %d scenarios and %d locks", state.scenarios, state.lockCreations)
	return nil
}
