package groups

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"net/http"
	pathpkg "path"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictCollectionLockCaseID = "19b.19-collection-lock-depth-move-matrix"

type strictCollectionResult int

const (
	strictCollectionSuccess strictCollectionResult = iota
	strictCollectionReduced
	strictCollectionFailure
)

type strictCollectionProfile int

const (
	strictCollectionUnlocked strictCollectionProfile = iota
	strictCollectionDepth0
	strictCollectionDepthInfinity
)

type strictCollectionToken struct {
	value string
	root  string
}

type strictCollectionLockState struct {
	base          *strictAlreadyRunState
	known         map[string]bool
	locks         map[string]map[string]bool
	lockCreations int
	moves         int
}

type strictCollectionFileMove struct {
	label                 string
	source                string
	destination           string
	body                  string
	available             []strictCollectionToken
	sourceLockRoot        string
	destinationLockRoot   string
	sourceLockTokens      []string
	destinationLockTokens []string
	sourceMemberTokens    []string
	destMemberTokens      []string
}

type strictCollectionTreeMove struct {
	label                 string
	source                string
	destination           string
	nested                string
	body                  string
	available             []strictCollectionToken
	sourceLockRoot        string
	destinationLockRoot   string
	sourceLockTokens      []string
	destinationLockTokens []string
	sourceRootTokens      []string
	destRootTokens        []string
	sourceNestedTokens    []string
	destNestedTokens      []string
}

func strictCollectionValues(tokens []strictCollectionToken) []string {
	values := make([]string, 0, len(tokens))
	for _, token := range tokens {
		if token.value != "" {
			values = append(values, token.value)
		}
	}
	sort.Strings(values)
	return values
}

func strictCollectionHeaderPath(value string) string {
	value = strictHrefPath(value)
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return value
}

func strictCollectionIf(tokens []strictCollectionToken) string {
	seen := map[string]bool{}
	ordered := append([]strictCollectionToken(nil), tokens...)
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].root == ordered[j].root {
			return ordered[i].value < ordered[j].value
		}
		return ordered[i].root < ordered[j].root
	})
	var productions []string
	for _, token := range ordered {
		if token.value == "" || token.root == "" {
			continue
		}
		key := token.root + "\x00" + token.value
		if seen[key] {
			continue
		}
		seen[key] = true
		productions = append(productions, "<"+strictCollectionHeaderPath(token.root)+"> (<"+token.value+">)")
	}
	return strings.Join(productions, " ")
}

func strictCollectionSubsets(tokens []strictCollectionToken) [][]strictCollectionToken {
	var subsets [][]strictCollectionToken
	for size := 0; size <= len(tokens); size++ {
		for mask := 0; mask < 1<<len(tokens); mask++ {
			if bits.OnesCount(uint(mask)) != size {
				continue
			}
			var subset []strictCollectionToken
			for index, token := range tokens {
				if mask&(1<<index) != 0 {
					subset = append(subset, token)
				}
			}
			subsets = append(subsets, subset)
		}
	}
	return subsets
}

func strictCollectionTrack(state *strictCollectionLockState, path string) {
	if state.known[path] {
		return
	}
	state.known[path] = true
	state.base.generated = append(state.base.generated, path)
	state.base.t.Fixtures.Track(path)
}

func strictCollectionTrackLock(state *strictCollectionLockState, path, token string) {
	if token == "" {
		return
	}
	if state.locks[path] == nil {
		state.locks[path] = map[string]bool{}
	}
	state.locks[path][token] = true
}

func strictCollectionPolicy(t *harness.T, label string, response *client.Response, want string) strictCollectionResult {
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusLocked, http.StatusNotImplemented:
		t.Notef("reduced coverage: %s returned HTTP %d", label, response.Status)
		return strictCollectionReduced
	default:
		t.Errorf("%s returned HTTP %d, want %s", label, response.Status, want)
		return strictCollectionFailure
	}
}

func strictCollectionCreateCollection(ctx context.Context, state *strictCollectionLockState, path string) (strictCollectionResult, error) {
	t := state.base.t
	preflight, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictCollectionFailure, err
	}
	if preflight.Status != http.StatusNotFound {
		t.Errorf("fixture collection %s preflight returned HTTP %d, want 404", path, preflight.Status)
		return strictCollectionFailure, nil
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", path, nil, nil)
	if err != nil {
		return strictCollectionFailure, err
	}
	strictNoteStatus(t, "19b.19 MKCOL "+path, response)
	if response.Status != http.StatusCreated {
		return strictCollectionPolicy(t, "19b.19 MKCOL "+path, response, "201"), nil
	}
	strictCollectionTrack(state, path)
	return strictCollectionSuccess, nil
}

func strictCollectionCreateFile(ctx context.Context, state *strictCollectionLockState, path, body string) (strictCollectionResult, error) {
	t := state.base.t
	preflight, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictCollectionFailure, err
	}
	if preflight.Status != http.StatusNotFound {
		t.Errorf("fixture file %s preflight returned HTTP %d, want 404", path, preflight.Status)
		return strictCollectionFailure, nil
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return strictCollectionFailure, err
	}
	strictNoteStatus(t, "19b.19 fixture PUT "+path, response)
	if response.Status != http.StatusCreated {
		return strictCollectionPolicy(t, "19b.19 fixture PUT "+path, response, "201"), nil
	}
	strictCollectionTrack(state, path)
	get, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictCollectionFailure, err
	}
	if get.Status != http.StatusOK || string(get.Body) != body {
		t.Errorf("fixture file %s readback returned HTTP %d body %q, want 200 %q", path, get.Status, get.Body, body)
		return strictCollectionFailure, nil
	}
	return strictCollectionSuccess, nil
}

func strictCollectionLock(ctx context.Context, state *strictCollectionLockState, path, depth, scope string) (strictCollectionToken, strictCollectionResult, error) {
	t := state.base.t
	body := dav.LockBody("caldavtest", 300)
	if scope == "shared" {
		body = dav.LockBodyShared("caldavtest", 300)
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", path, body, map[string]string{"Depth": depth, "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictCollectionToken{}, strictCollectionFailure, err
	}
	strictNoteStatus(t, "19b.19 LOCK "+path, response)
	strictCollectionTrackLock(state, path, strictUnmappedResponseToken(response))
	if response.Status != http.StatusOK {
		return strictCollectionToken{}, strictCollectionPolicy(t, "19b.19 LOCK "+path, response, "200"), nil
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	actives, ok := strictClass2ResponseActives(t, "19b.19 LOCK "+path, response)
	if !ok {
		return strictCollectionToken{}, strictCollectionFailure, nil
	}
	if token == "" || len(actives) != 1 || actives[0].token != token {
		t.Errorf("19b.19 LOCK %s header/activelock token mismatch", path)
		return strictCollectionToken{}, strictCollectionFailure, nil
	}
	active := actives[0]
	if !active.write || active.scope != scope || active.depth != depth {
		t.Errorf("19b.19 LOCK %s write/scope/depth = %t/%q/%q, want true/%q/%q", path, active.write, active.scope, active.depth, scope, depth)
		return strictCollectionToken{}, strictCollectionFailure, nil
	}
	strictCollectionTrackLock(state, path, token)
	state.lockCreations++
	return strictCollectionToken{value: token, root: path}, strictCollectionSuccess, nil
}

func strictCollectionExpectLocks(ctx context.Context, state *strictCollectionLockState, path, label string, want []string) (strictCollectionResult, error) {
	t := state.base.t
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<D:lockdiscovery/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return strictCollectionFailure, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207", label, response.Status)
		return strictCollectionFailure, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return strictCollectionFailure, nil
	}
	resource := strictXMLResponse(root, path)
	if resource == nil {
		t.Errorf("%s omitted the exact resource response", label)
		return strictCollectionFailure, nil
	}
	discovery := strictXMLProperty(resource, davNamespace, "lockdiscovery", 200)
	if discovery == nil {
		t.Errorf("%s omitted successful DAV:lockdiscovery", label)
		return strictCollectionFailure, nil
	}
	var got []string
	for _, node := range strictXMLChildren(discovery, davNamespace, "activelock") {
		active := strictClass2ParseActive(node)
		if active.token != "" {
			got = append(got, active.token)
		}
	}
	sort.Strings(got)
	expected := append([]string(nil), want...)
	sort.Strings(expected)
	if strings.Join(got, "\x00") != strings.Join(expected, "\x00") {
		t.Errorf("%s lock tokens = %v, want %v", label, got, expected)
		return strictCollectionFailure, nil
	}
	return strictCollectionSuccess, nil
}

func strictCollectionMember(ctx context.Context, state *strictCollectionLockState, parent, target, label string, present bool) (strictCollectionResult, error) {
	t := state.base.t
	response, err := t.Fixtures.Request(ctx, "PROPFIND", parent, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "1"})
	if err != nil {
		return strictCollectionFailure, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207", label, response.Status)
		return strictCollectionFailure, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return strictCollectionFailure, nil
	}
	count := 0
	for _, item := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(item, davNamespace, "href"))
		if strictCollectionHeaderPath(href) == strictCollectionHeaderPath(target) {
			count++
		}
	}
	want := 0
	if present {
		want = 1
	}
	if count != want {
		t.Errorf("%s membership count for %s = %d, want %d", label, target, count, want)
		return strictCollectionFailure, nil
	}
	return strictCollectionSuccess, nil
}

func strictCollectionMoveStatus(t *harness.T, label string, response *client.Response, want int) strictCollectionResult {
	strictNoteStatus(t, label, response)
	if response.Status != want {
		t.Errorf("%s returned HTTP %d, want %d", label, response.Status, want)
		return strictCollectionFailure
	}
	if want == http.StatusLocked {
		strictNotePrecondition(t, label, response.Body, davNamespace, "lock-token-submitted")
	}
	return strictCollectionSuccess
}

func strictCollectionVerifyFileMove(ctx context.Context, state *strictCollectionLockState, fixture *strictCollectionFileMove, moved bool) (strictCollectionResult, error) {
	t := state.base.t
	label := fixture.label
	source, err := t.Fixtures.GET(ctx, fixture.source)
	if err != nil {
		return strictCollectionFailure, err
	}
	if moved {
		if source.Status != http.StatusNotFound {
			t.Errorf("%s source GET returned HTTP %d after MOVE, want 404", label, source.Status)
			return strictCollectionFailure, nil
		}
	} else if source.Status != http.StatusOK || string(source.Body) != fixture.body {
		t.Errorf("%s rejected MOVE changed source to HTTP %d body %q, want 200 %q", label, source.Status, source.Body, fixture.body)
		return strictCollectionFailure, nil
	}
	destination, err := t.Fixtures.GET(ctx, fixture.destination)
	if err != nil {
		return strictCollectionFailure, err
	}
	if moved {
		if destination.Status != http.StatusOK || string(destination.Body) != fixture.body {
			t.Errorf("%s destination GET returned HTTP %d body %q, want 200 %q", label, destination.Status, destination.Body, fixture.body)
			return strictCollectionFailure, nil
		}
	} else {
		if destination.Status >= 200 && destination.Status < 300 {
			strictCollectionTrack(state, fixture.destination)
		}
		if destination.Status != http.StatusNotFound {
			t.Errorf("%s rejected MOVE created destination with HTTP %d, want 404", label, destination.Status)
			return strictCollectionFailure, nil
		}
	}
	sourceParent := pathpkg.Dir(fixture.source)
	destinationParent := pathpkg.Dir(fixture.destination)
	result, err := strictCollectionMember(ctx, state, sourceParent, fixture.source, label+" source membership", !moved)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionMember(ctx, state, destinationParent, fixture.destination, label+" destination membership", moved)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionExpectLocks(ctx, state, fixture.sourceLockRoot, label+" source collection locks", fixture.sourceLockTokens)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionExpectLocks(ctx, state, fixture.destinationLockRoot, label+" destination collection locks", fixture.destinationLockTokens)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	if moved {
		return strictCollectionExpectLocks(ctx, state, fixture.destination, label+" destination member locks", fixture.destMemberTokens)
	}
	return strictCollectionExpectLocks(ctx, state, fixture.source, label+" source member locks", fixture.sourceMemberTokens)
}

func strictCollectionRunFileMove(ctx context.Context, state *strictCollectionLockState, fixture *strictCollectionFileMove) (strictCollectionResult, error) {
	preflight, err := state.base.t.Fixtures.GET(ctx, fixture.destination)
	if err != nil {
		return strictCollectionFailure, err
	}
	if preflight.Status != http.StatusNotFound {
		state.base.t.Errorf("%s destination preflight returned HTTP %d, want 404", fixture.label, preflight.Status)
		return strictCollectionFailure, nil
	}
	for _, subset := range strictCollectionSubsets(fixture.available) {
		want := http.StatusLocked
		moved := false
		if len(subset) == len(fixture.available) {
			want = http.StatusCreated
			moved = true
		}
		headers := map[string]string{"Destination": strictCollectionHeaderPath(fixture.destination), "Overwrite": "F"}
		if value := strictCollectionIf(subset); value != "" {
			headers["If"] = value
		}
		response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "MOVE", fixture.source, nil, headers)
		if err != nil {
			return strictCollectionFailure, err
		}
		if response.Status >= 200 && response.Status < 300 {
			strictCollectionTrack(state, fixture.destination)
		}
		result := strictCollectionMoveStatus(state.base.t, fixture.label+" MOVE", response, want)
		if result != strictCollectionSuccess {
			return result, nil
		}
		if moved {
			state.moves++
		}
		result, err = strictCollectionVerifyFileMove(ctx, state, fixture, moved)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		if moved {
			return strictCollectionSuccess, nil
		}
	}
	return strictCollectionFailure, nil
}

func strictCollectionPutProbe(ctx context.Context, state *strictCollectionLockState, label, path, body string, tokens []strictCollectionToken, want, readStatus int, readBody string) (strictCollectionResult, error) {
	t := state.base.t
	headers := map[string]string{"Content-Type": "text/plain; charset=utf-8"}
	if value := strictCollectionIf(tokens); value != "" {
		headers["If"] = value
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, []byte(body), headers)
	if err != nil {
		return strictCollectionFailure, err
	}
	if response.Status >= 200 && response.Status < 300 && !state.known[path] {
		strictCollectionTrack(state, path)
	}
	strictNoteStatus(t, label, response)
	result := strictCollectionSuccess
	if want == http.StatusLocked {
		if response.Status != http.StatusLocked {
			t.Errorf("%s returned HTTP %d, want 423", label, response.Status)
			result = strictCollectionFailure
		} else {
			strictNotePrecondition(t, label, response.Body, davNamespace, "lock-token-submitted")
		}
	} else if want == http.StatusCreated && response.Status != http.StatusCreated {
		t.Errorf("%s returned HTTP %d, want 201", label, response.Status)
		result = strictCollectionFailure
	} else if want != http.StatusCreated {
		switch response.Status {
		case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		default:
			t.Errorf("%s returned HTTP %d, want 200, 201, or 204", label, response.Status)
			result = strictCollectionFailure
		}
	}
	if result != strictCollectionSuccess {
		return result, nil
	}
	get, err := t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictCollectionFailure, err
	}
	if get.Status != readStatus || string(get.Body) != readBody {
		t.Errorf("%s readback returned HTTP %d body %q, want %d %q", label, get.Status, get.Body, readStatus, readBody)
		return strictCollectionFailure, nil
	}
	return strictCollectionSuccess, nil
}

func strictCollectionProfileDepth(profile strictCollectionProfile) string {
	if profile == strictCollectionDepth0 {
		return "0"
	}
	return "infinity"
}

func strictCollectionRunCross(ctx context.Context, state *strictCollectionLockState, label string, sourceProfile, destinationProfile strictCollectionProfile) (strictCollectionResult, error) {
	base := state.base.root + "/" + label
	sourceCollection := base + "/src"
	destinationCollection := base + "/dst"
	source := sourceCollection + "/member.txt"
	destination := destinationCollection + "/member.txt"
	for _, collection := range []string{base, sourceCollection, destinationCollection} {
		result, err := strictCollectionCreateCollection(ctx, state, collection)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	body := label + "-original"
	result, err := strictCollectionCreateFile(ctx, state, source, body)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	var sourceToken, destinationToken strictCollectionToken
	if sourceProfile != strictCollectionUnlocked {
		sourceToken, result, err = strictCollectionLock(ctx, state, sourceCollection, strictCollectionProfileDepth(sourceProfile), "exclusive")
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	if destinationProfile != strictCollectionUnlocked {
		destinationToken, result, err = strictCollectionLock(ctx, state, destinationCollection, strictCollectionProfileDepth(destinationProfile), "exclusive")
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	fixture := &strictCollectionFileMove{
		label: label, source: source, destination: destination, body: body,
		available:      []strictCollectionToken{sourceToken, destinationToken},
		sourceLockRoot: sourceCollection, destinationLockRoot: destinationCollection,
		sourceLockTokens: strictCollectionValues([]strictCollectionToken{sourceToken}), destinationLockTokens: strictCollectionValues([]strictCollectionToken{destinationToken}),
	}
	if sourceProfile == strictCollectionDepthInfinity {
		fixture.sourceMemberTokens = strictCollectionValues([]strictCollectionToken{sourceToken})
	}
	if destinationProfile == strictCollectionDepthInfinity {
		fixture.destMemberTokens = strictCollectionValues([]strictCollectionToken{destinationToken})
	}
	fixture.available = nil
	for _, token := range []strictCollectionToken{sourceToken, destinationToken} {
		if token.value != "" {
			fixture.available = append(fixture.available, token)
		}
	}
	result, err = strictCollectionRunFileMove(ctx, state, fixture)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	after := label + "-after"
	if destinationProfile == strictCollectionDepthInfinity {
		result, err = strictCollectionPutProbe(ctx, state, label+" destination content without token", destination, "must-not-change", nil, http.StatusLocked, http.StatusOK, body)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		if sourceToken.value != "" {
			result, err = strictCollectionPutProbe(ctx, state, label+" destination content with old source token", destination, "must-not-change", []strictCollectionToken{sourceToken}, http.StatusLocked, http.StatusOK, body)
			if err != nil || result != strictCollectionSuccess {
				return result, err
			}
		}
		return strictCollectionPutProbe(ctx, state, label+" destination content with target token", destination, after, []strictCollectionToken{destinationToken}, http.StatusNoContent, http.StatusOK, after)
	}
	return strictCollectionPutProbe(ctx, state, label+" destination content without token", destination, after, nil, http.StatusNoContent, http.StatusOK, after)
}

func strictCollectionRunDepth0Member(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
	label := "member0"
	base := state.base.root + "/" + label
	sourceCollection := base + "/src"
	destinationCollection := base + "/dst"
	source := sourceCollection + "/member.txt"
	destination := destinationCollection + "/member.txt"
	for _, collection := range []string{base, sourceCollection, destinationCollection} {
		result, err := strictCollectionCreateCollection(ctx, state, collection)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	result, err := strictCollectionCreateFile(ctx, state, source, "member0-original")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	collectionToken, result, err := strictCollectionLock(ctx, state, sourceCollection, "0", "exclusive")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	memberToken, result, err := strictCollectionLock(ctx, state, source, "0", "exclusive")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	for _, probe := range []struct {
		label  string
		tokens []strictCollectionToken
		want   int
		body   string
		read   string
	}{
		{label: "member0 content without tokens", want: http.StatusLocked, body: "must-not-change", read: "member0-original"},
		{label: "member0 content with collection token only", tokens: []strictCollectionToken{collectionToken}, want: http.StatusLocked, body: "must-not-change", read: "member0-original"},
		{label: "member0 content with member token only", tokens: []strictCollectionToken{memberToken}, want: http.StatusNoContent, body: "member0-content", read: "member0-content"},
	} {
		result, err = strictCollectionPutProbe(ctx, state, probe.label, source, probe.body, probe.tokens, probe.want, http.StatusOK, probe.read)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	fixture := &strictCollectionFileMove{
		label: label, source: source, destination: destination, body: "member0-content",
		available:      []strictCollectionToken{collectionToken, memberToken},
		sourceLockRoot: sourceCollection, destinationLockRoot: destinationCollection,
		sourceLockTokens: strictCollectionValues([]strictCollectionToken{collectionToken}), sourceMemberTokens: strictCollectionValues([]strictCollectionToken{memberToken}),
	}
	result, err = strictCollectionRunFileMove(ctx, state, fixture)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	return strictCollectionPutProbe(ctx, state, "member0 destination content without token", destination, "member0-after", nil, http.StatusNoContent, http.StatusOK, "member0-after")
}

func strictCollectionRunThreeToken(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
	label := "three"
	base := state.base.root + "/" + label
	sourceCollection := base + "/src"
	destinationCollection := base + "/dst"
	source := sourceCollection + "/member.txt"
	destination := destinationCollection + "/member.txt"
	for _, collection := range []string{base, sourceCollection, destinationCollection} {
		result, err := strictCollectionCreateCollection(ctx, state, collection)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	result, err := strictCollectionCreateFile(ctx, state, source, "three-original")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	sourceToken, result, err := strictCollectionLock(ctx, state, sourceCollection, "infinity", "shared")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	memberToken, result, err := strictCollectionLock(ctx, state, source, "0", "shared")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	destinationToken, result, err := strictCollectionLock(ctx, state, destinationCollection, "infinity", "shared")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	for _, probe := range []struct {
		label  string
		tokens []strictCollectionToken
		want   int
		body   string
		read   string
	}{
		{label: "three content without tokens", want: http.StatusLocked, body: "must-not-change", read: "three-original"},
		{label: "three content with source token only", tokens: []strictCollectionToken{sourceToken}, want: http.StatusLocked, body: "must-not-change", read: "three-original"},
		{label: "three content with member token only", tokens: []strictCollectionToken{memberToken}, want: http.StatusLocked, body: "must-not-change", read: "three-original"},
		{label: "three content with source and member tokens", tokens: []strictCollectionToken{sourceToken, memberToken}, want: http.StatusNoContent, body: "three-content", read: "three-content"},
	} {
		result, err = strictCollectionPutProbe(ctx, state, probe.label, source, probe.body, probe.tokens, probe.want, http.StatusOK, probe.read)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	fixture := &strictCollectionFileMove{
		label: label, source: source, destination: destination, body: "three-content",
		available:      []strictCollectionToken{sourceToken, memberToken, destinationToken},
		sourceLockRoot: sourceCollection, destinationLockRoot: destinationCollection,
		sourceLockTokens: strictCollectionValues([]strictCollectionToken{sourceToken}), destinationLockTokens: strictCollectionValues([]strictCollectionToken{destinationToken}),
		sourceMemberTokens: strictCollectionValues([]strictCollectionToken{sourceToken, memberToken}), destMemberTokens: strictCollectionValues([]strictCollectionToken{destinationToken}),
	}
	result, err = strictCollectionRunFileMove(ctx, state, fixture)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	for _, probe := range []struct {
		label  string
		tokens []strictCollectionToken
		want   int
		body   string
		read   string
	}{
		{label: "three destination content without tokens", want: http.StatusLocked, body: "must-not-change", read: "three-content"},
		{label: "three destination content with old source token", tokens: []strictCollectionToken{sourceToken}, want: http.StatusLocked, body: "must-not-change", read: "three-content"},
		{label: "three destination content with old source and member tokens", tokens: []strictCollectionToken{sourceToken, memberToken}, want: http.StatusLocked, body: "must-not-change", read: "three-content"},
		{label: "three destination content with target token", tokens: []strictCollectionToken{destinationToken}, want: http.StatusNoContent, body: "three-after", read: "three-after"},
	} {
		result, err = strictCollectionPutProbe(ctx, state, probe.label, destination, probe.body, probe.tokens, probe.want, http.StatusOK, probe.read)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	return strictCollectionSuccess, nil
}

func strictCollectionRunRename(ctx context.Context, state *strictCollectionLockState, profile strictCollectionProfile) (strictCollectionResult, error) {
	label := "rename0"
	if profile == strictCollectionDepthInfinity {
		label = "renameI"
	}
	base := state.base.root + "/" + label
	parent := base + "/parent"
	source := parent + "/member.txt"
	destination := parent + "/renamed.txt"
	for _, collection := range []string{base, parent} {
		result, err := strictCollectionCreateCollection(ctx, state, collection)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	body := label + "-original"
	result, err := strictCollectionCreateFile(ctx, state, source, body)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	token, result, err := strictCollectionLock(ctx, state, parent, strictCollectionProfileDepth(profile), "exclusive")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	fixture := &strictCollectionFileMove{
		label: label, source: source, destination: destination, body: body,
		available: []strictCollectionToken{token}, sourceLockRoot: parent, destinationLockRoot: parent,
		sourceLockTokens: strictCollectionValues([]strictCollectionToken{token}), destinationLockTokens: strictCollectionValues([]strictCollectionToken{token}),
	}
	if profile == strictCollectionDepthInfinity {
		fixture.sourceMemberTokens = strictCollectionValues([]strictCollectionToken{token})
		fixture.destMemberTokens = strictCollectionValues([]strictCollectionToken{token})
	}
	result, err = strictCollectionRunFileMove(ctx, state, fixture)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	after := label + "-after"
	if profile == strictCollectionDepthInfinity {
		result, err = strictCollectionPutProbe(ctx, state, label+" renamed content without token", destination, "must-not-change", nil, http.StatusLocked, http.StatusOK, body)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		return strictCollectionPutProbe(ctx, state, label+" renamed content with parent token", destination, after, []strictCollectionToken{token}, http.StatusNoContent, http.StatusOK, after)
	}
	return strictCollectionPutProbe(ctx, state, label+" renamed content without token", destination, after, nil, http.StatusNoContent, http.StatusOK, after)
}

func strictCollectionCheckCollectionResponse(t *harness.T, label, path string, response *client.Response) bool {
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed XML: %v", label, err)
		return false
	}
	resource := strictXMLResponse(root, path)
	if resource == nil {
		t.Errorf("%s omitted the exact resource response", label)
		return false
	}
	resourceType := strictXMLProperty(resource, davNamespace, "resourcetype", 200)
	if resourceType == nil || strictXMLFirst(resourceType, davNamespace, "collection") == nil {
		t.Errorf("%s DAV:resourcetype is not a collection", label)
		return false
	}
	return true
}

func strictCollectionVerifyTreeMove(ctx context.Context, state *strictCollectionLockState, fixture *strictCollectionTreeMove, moved bool) (strictCollectionResult, error) {
	t := state.base.t
	label := fixture.label
	sourceNested := fixture.source + "/" + fixture.nested
	destinationNested := fixture.destination + "/" + fixture.nested
	source, err := t.Fixtures.Request(ctx, "PROPFIND", fixture.source, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return strictCollectionFailure, err
	}
	destination, err := t.Fixtures.Request(ctx, "PROPFIND", fixture.destination, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return strictCollectionFailure, err
	}
	if moved {
		if source.Status != http.StatusNotFound || destination.Status != http.StatusMultiStatus {
			t.Errorf("%s collection MOVE source/destination statuses = %d/%d, want 404/207", label, source.Status, destination.Status)
			return strictCollectionFailure, nil
		}
		if !strictCollectionCheckCollectionResponse(t, label+" destination collection", fixture.destination, destination) {
			return strictCollectionFailure, nil
		}
	} else {
		if source.Status != http.StatusMultiStatus {
			t.Errorf("%s rejected collection MOVE source status = %d, want 207", label, source.Status)
			return strictCollectionFailure, nil
		}
		if !strictCollectionCheckCollectionResponse(t, label+" source collection", fixture.source, source) {
			return strictCollectionFailure, nil
		}
		if destination.Status >= 200 && destination.Status < 300 {
			strictCollectionTrack(state, fixture.destination)
			strictCollectionTrack(state, destinationNested)
		}
		if destination.Status != http.StatusNotFound {
			t.Errorf("%s rejected collection MOVE destination status = %d, want 404", label, destination.Status)
			return strictCollectionFailure, nil
		}
	}
	sourceGet, err := t.Fixtures.GET(ctx, sourceNested)
	if err != nil {
		return strictCollectionFailure, err
	}
	destinationGet, err := t.Fixtures.GET(ctx, destinationNested)
	if err != nil {
		return strictCollectionFailure, err
	}
	if moved {
		if sourceGet.Status != http.StatusNotFound || destinationGet.Status != http.StatusOK || string(destinationGet.Body) != fixture.body {
			t.Errorf("%s moved nested readback source/destination = %d/%d %q, want 404/200 %q", label, sourceGet.Status, destinationGet.Status, destinationGet.Body, fixture.body)
			return strictCollectionFailure, nil
		}
	} else if sourceGet.Status != http.StatusOK || string(sourceGet.Body) != fixture.body || destinationGet.Status != http.StatusNotFound {
		t.Errorf("%s rejected nested readback source/destination = %d/%d, want 200/404", label, sourceGet.Status, destinationGet.Status)
		return strictCollectionFailure, nil
	}
	result, err := strictCollectionMember(ctx, state, pathpkg.Dir(fixture.source), fixture.source, label+" source membership", !moved)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionMember(ctx, state, pathpkg.Dir(fixture.destination), fixture.destination, label+" destination membership", moved)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	for _, check := range []struct {
		path   string
		label  string
		tokens []string
	}{
		{fixture.sourceLockRoot, label + " source parent locks", fixture.sourceLockTokens},
		{fixture.destinationLockRoot, label + " destination parent locks", fixture.destinationLockTokens},
	} {
		result, err = strictCollectionExpectLocks(ctx, state, check.path, check.label, check.tokens)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	if moved {
		result, err = strictCollectionExpectLocks(ctx, state, fixture.destination, label+" destination root locks", fixture.destRootTokens)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		return strictCollectionExpectLocks(ctx, state, destinationNested, label+" destination nested locks", fixture.destNestedTokens)
	}
	result, err = strictCollectionExpectLocks(ctx, state, fixture.source, label+" source root locks", fixture.sourceRootTokens)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	return strictCollectionExpectLocks(ctx, state, sourceNested, label+" source nested locks", fixture.sourceNestedTokens)
}

func strictCollectionRunTreeMove(ctx context.Context, state *strictCollectionLockState, fixture *strictCollectionTreeMove) (strictCollectionResult, error) {
	preflight, err := state.base.t.Fixtures.Request(ctx, "PROPFIND", fixture.destination, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return strictCollectionFailure, err
	}
	if preflight.Status != http.StatusNotFound {
		state.base.t.Errorf("%s destination preflight returned HTTP %d, want 404", fixture.label, preflight.Status)
		return strictCollectionFailure, nil
	}
	for _, subset := range strictCollectionSubsets(fixture.available) {
		want := http.StatusLocked
		moved := false
		if len(subset) == len(fixture.available) {
			want = http.StatusCreated
			moved = true
		}
		headers := map[string]string{"Destination": strictCollectionHeaderPath(fixture.destination), "Overwrite": "F"}
		if value := strictCollectionIf(subset); value != "" {
			headers["If"] = value
		}
		response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "MOVE", fixture.source, nil, headers)
		if err != nil {
			return strictCollectionFailure, err
		}
		if response.Status >= 200 && response.Status < 300 {
			strictCollectionTrack(state, fixture.destination)
			strictCollectionTrack(state, fixture.destination+"/"+fixture.nested)
		}
		result := strictCollectionMoveStatus(state.base.t, fixture.label+" collection MOVE", response, want)
		if result != strictCollectionSuccess {
			return result, nil
		}
		if moved {
			state.moves++
		}
		result, err = strictCollectionVerifyTreeMove(ctx, state, fixture, moved)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		if moved {
			return strictCollectionSuccess, nil
		}
	}
	return strictCollectionFailure, nil
}

func strictCollectionRunHierarchy(ctx context.Context, state *strictCollectionLockState, profile strictCollectionProfile) (strictCollectionResult, error) {
	label := "hierarchy0"
	if profile == strictCollectionDepthInfinity {
		label = "hierarchyI"
	}
	base := state.base.root + "/" + label
	parent := base + "/parent"
	fileChild := parent + "/file-child"
	moveChild := parent + "/move-child"
	other := parent + "/other"
	for _, collection := range []string{base, parent, fileChild, moveChild, other} {
		result, err := strictCollectionCreateCollection(ctx, state, collection)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	fileNested := fileChild + "/nested.txt"
	moveNested := moveChild + "/nested.txt"
	fileBody := label + "-file-original"
	moveBody := label + "-move-original"
	for _, fixture := range []struct {
		path string
		body string
	}{{fileNested, fileBody}, {moveNested, moveBody}} {
		result, err := strictCollectionCreateFile(ctx, state, fixture.path, fixture.body)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	token, result, err := strictCollectionLock(ctx, state, parent, strictCollectionProfileDepth(profile), "exclusive")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	fileAfter := label + "-file-content"
	if profile == strictCollectionDepthInfinity {
		result, err = strictCollectionPutProbe(ctx, state, label+" nested content without token", fileNested, "must-not-change", nil, http.StatusLocked, http.StatusOK, fileBody)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		result, err = strictCollectionPutProbe(ctx, state, label+" nested content with parent token", fileNested, fileAfter, []strictCollectionToken{token}, http.StatusNoContent, http.StatusOK, fileAfter)
	} else {
		result, err = strictCollectionPutProbe(ctx, state, label+" nested content without token", fileNested, fileAfter, nil, http.StatusNoContent, http.StatusOK, fileAfter)
	}
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	newPath := other + "/new.txt"
	newBody := label + "-new"
	if profile == strictCollectionDepthInfinity {
		result, err = strictCollectionPutProbe(ctx, state, label+" new descendant without token", newPath, "must-not-change", nil, http.StatusLocked, http.StatusNotFound, "")
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		result, err = strictCollectionPutProbe(ctx, state, label+" new descendant with parent token", newPath, newBody, []strictCollectionToken{token}, http.StatusCreated, http.StatusOK, newBody)
	} else {
		result, err = strictCollectionPutProbe(ctx, state, label+" new descendant without token", newPath, newBody, nil, http.StatusCreated, http.StatusOK, newBody)
	}
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	if profile == strictCollectionDepthInfinity {
		result, err = strictCollectionPutProbe(ctx, state, label+" new descendant remains locked", newPath, "must-not-change", nil, http.StatusLocked, http.StatusOK, newBody)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	outsideFile := base + "/outside.txt"
	fileFixture := &strictCollectionFileMove{
		label: label + " nested MOVE", source: fileNested, destination: outsideFile, body: fileAfter,
		sourceLockRoot: parent, destinationLockRoot: base, sourceLockTokens: strictCollectionValues([]strictCollectionToken{token}),
	}
	if profile == strictCollectionDepthInfinity {
		fileFixture.available = []strictCollectionToken{token}
		fileFixture.sourceMemberTokens = strictCollectionValues([]strictCollectionToken{token})
	}
	result, err = strictCollectionRunFileMove(ctx, state, fileFixture)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionPutProbe(ctx, state, label+" moved nested content without token", outsideFile, label+"-outside-after", nil, http.StatusNoContent, http.StatusOK, label+"-outside-after")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	outsideChild := base + "/outside-child"
	treeFixture := &strictCollectionTreeMove{
		label: label + " subtree MOVE", source: moveChild, destination: outsideChild, nested: "nested.txt", body: moveBody,
		available: []strictCollectionToken{token}, sourceLockRoot: parent, destinationLockRoot: base,
		sourceLockTokens: strictCollectionValues([]strictCollectionToken{token}),
	}
	if profile == strictCollectionDepthInfinity {
		treeFixture.sourceRootTokens = strictCollectionValues([]strictCollectionToken{token})
		treeFixture.sourceNestedTokens = strictCollectionValues([]strictCollectionToken{token})
	}
	result, err = strictCollectionRunTreeMove(ctx, state, treeFixture)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	return strictCollectionPutProbe(ctx, state, label+" moved subtree nested content without token", outsideChild+"/nested.txt", label+"-child-after", nil, http.StatusNoContent, http.StatusOK, label+"-child-after")
}

func strictCollectionRunDestinationTree(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
	label := "dest-subtree"
	base := state.base.root + "/" + label
	sourceParent := base + "/src"
	destinationParent := base + "/dst"
	source := sourceParent + "/child"
	destination := destinationParent + "/child"
	nested := "nested.txt"
	body := "dest-subtree-original"
	for _, collection := range []string{base, sourceParent, destinationParent, source} {
		result, err := strictCollectionCreateCollection(ctx, state, collection)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	result, err := strictCollectionCreateFile(ctx, state, source+"/"+nested, body)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	token, result, err := strictCollectionLock(ctx, state, destinationParent, "infinity", "exclusive")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	fixture := &strictCollectionTreeMove{
		label: label, source: source, destination: destination, nested: nested, body: body,
		available: []strictCollectionToken{token}, sourceLockRoot: sourceParent, destinationLockRoot: destinationParent,
		destinationLockTokens: strictCollectionValues([]strictCollectionToken{token}),
		destRootTokens:        strictCollectionValues([]strictCollectionToken{token}), destNestedTokens: strictCollectionValues([]strictCollectionToken{token}),
	}
	result, err = strictCollectionRunTreeMove(ctx, state, fixture)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	destinationNested := destination + "/" + nested
	result, err = strictCollectionPutProbe(ctx, state, label+" nested content without token", destinationNested, "must-not-change", nil, http.StatusLocked, http.StatusOK, body)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionPutProbe(ctx, state, label+" nested content with target token", destinationNested, "dest-subtree-content", []strictCollectionToken{token}, http.StatusNoContent, http.StatusOK, "dest-subtree-content")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	newPath := destination + "/new.txt"
	result, err = strictCollectionPutProbe(ctx, state, label+" new descendant without token", newPath, "must-not-change", nil, http.StatusLocked, http.StatusNotFound, "")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionPutProbe(ctx, state, label+" new descendant with target token", newPath, "dest-subtree-new", []strictCollectionToken{token}, http.StatusCreated, http.StatusOK, "dest-subtree-new")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	return strictCollectionPutProbe(ctx, state, label+" new descendant remains locked", newPath, "must-not-change", nil, http.StatusLocked, http.StatusOK, "dest-subtree-new")
}

func strictCollectionPropertyProbe(ctx context.Context, state *strictCollectionLockState, label, path, value string, tokens []strictCollectionToken, want int, readValue string) (strictCollectionResult, error) {
	t := state.base.t
	property := `<X:marker xmlns:X="` + testNamespace + `">` + strictLiveEscape(value) + `</X:marker>`
	headers := map[string]string{"Content-Type": "application/xml; charset=utf-8"}
	if header := strictCollectionIf(tokens); header != "" {
		headers["If"] = header
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPPATCH", path, dav.PropPatchSetBody(property), headers)
	if err != nil {
		return strictCollectionFailure, err
	}
	result := strictCollectionMoveStatus(t, label, response, want)
	if result != strictCollectionSuccess {
		return result, nil
	}
	readback, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<X:marker xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return strictCollectionFailure, err
	}
	strictNoteStatus(t, label+" property readback", readback)
	if readback.Status != http.StatusMultiStatus {
		t.Errorf("%s property readback returned HTTP %d, want 207", label, readback.Status)
		return strictCollectionFailure, nil
	}
	root, err := strictParseXML(readback.Body)
	if err != nil {
		t.Errorf("%s property readback returned malformed XML: %v", label, err)
		return strictCollectionFailure, nil
	}
	resource := strictXMLResponse(root, path)
	if resource == nil {
		t.Errorf("%s property readback omitted the exact resource", label)
		return strictCollectionFailure, nil
	}
	marker := strictXMLProperty(resource, testNamespace, "marker", 200)
	if marker == nil || strictXMLText(marker) != readValue {
		t.Errorf("%s marker = %q, want %q", label, strictXMLText(marker), readValue)
		return strictCollectionFailure, nil
	}
	return strictCollectionSuccess, nil
}

func strictCollectionRunProperties(ctx context.Context, state *strictCollectionLockState, profile strictCollectionProfile) (strictCollectionResult, error) {
	label := "properties0"
	if profile == strictCollectionDepthInfinity {
		label = "propertiesI"
	}
	base := state.base.root + "/" + label
	parent := base + "/parent"
	member := parent + "/member.txt"
	for _, collection := range []string{base, parent} {
		result, err := strictCollectionCreateCollection(ctx, state, collection)
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	result, err := strictCollectionCreateFile(ctx, state, member, label+"-body")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	for _, path := range []string{parent, member} {
		result, err = strictCollectionPropertyProbe(ctx, state, label+" fixture marker "+path, path, "original", nil, http.StatusMultiStatus, "original")
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
	}
	token, result, err := strictCollectionLock(ctx, state, parent, strictCollectionProfileDepth(profile), "exclusive")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	parentValue := label + "-parent"
	result, err = strictCollectionPropertyProbe(ctx, state, label+" collection property without token", parent, "must-not-change", nil, http.StatusLocked, "original")
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	result, err = strictCollectionPropertyProbe(ctx, state, label+" collection property with token", parent, parentValue, []strictCollectionToken{token}, http.StatusMultiStatus, parentValue)
	if err != nil || result != strictCollectionSuccess {
		return result, err
	}
	memberValue := label + "-member"
	if profile == strictCollectionDepthInfinity {
		result, err = strictCollectionPropertyProbe(ctx, state, label+" member property without token", member, "must-not-change", nil, http.StatusLocked, "original")
		if err != nil || result != strictCollectionSuccess {
			return result, err
		}
		result, err = strictCollectionPropertyProbe(ctx, state, label+" member property with token", member, memberValue, []strictCollectionToken{token}, http.StatusMultiStatus, memberValue)
	} else {
		result, err = strictCollectionPropertyProbe(ctx, state, label+" member property without token", member, memberValue, nil, http.StatusMultiStatus, memberValue)
	}
	return result, err
}

func strictCollectionCleanup(ctx context.Context, state *strictCollectionLockState) error {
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

func runStrictCollectionLock(ctx context.Context, t *harness.T) (runErr error) {
	base := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-19")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictCollectionLockState{base: base, known: map[string]bool{}, locks: map[string]map[string]bool{}}
	defer func() {
		runErr = errors.Join(runErr, strictCollectionCleanup(ctx, state))
	}()
	if err := t.Fixtures.MKCOL(ctx, base.root); err != nil {
		return err
	}
	base.rootCreated = true
	state.known[base.root] = true
	if err := putText(ctx, t, base.sentinel, "unrelated-sentinel"); err != nil {
		return err
	}
	base.sentinelCreated = true
	state.known[base.sentinel] = true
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
	strictNoteStatus(t, "19b.19 parent OPTIONS", options)
	if options.Status < 200 || options.Status >= 300 || !strictHeaderToken(options.Headers, "DAV", "1") || !strictHeaderToken(options.Headers, "DAV", "2") {
		return fmt.Errorf("parent OPTIONS returned HTTP %d with DAV %q, want Class 1 and Class 2: %w", options.Status, options.Headers.Get("DAV"), fixtures.ErrUnsupported)
	}
	scenarios := []struct {
		label string
		run   func(context.Context, *strictCollectionLockState) (strictCollectionResult, error)
	}{
		{"IU", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "IU", strictCollectionDepthInfinity, strictCollectionUnlocked)
		}},
		{"UZ", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "UZ", strictCollectionUnlocked, strictCollectionDepth0)
		}},
		{"UI", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "UI", strictCollectionUnlocked, strictCollectionDepthInfinity)
		}},
		{"ZU", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "ZU", strictCollectionDepth0, strictCollectionUnlocked)
		}},
		{"ZZ", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "ZZ", strictCollectionDepth0, strictCollectionDepth0)
		}},
		{"ZI", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "ZI", strictCollectionDepth0, strictCollectionDepthInfinity)
		}},
		{"IZ", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "IZ", strictCollectionDepthInfinity, strictCollectionDepth0)
		}},
		{"II", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "II", strictCollectionDepthInfinity, strictCollectionDepthInfinity)
		}},
		{"UU", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunCross(ctx, state, "UU", strictCollectionUnlocked, strictCollectionUnlocked)
		}},
		{"member0", strictCollectionRunDepth0Member},
		{"three", strictCollectionRunThreeToken},
		{"rename0", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunRename(ctx, state, strictCollectionDepth0)
		}},
		{"renameI", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunRename(ctx, state, strictCollectionDepthInfinity)
		}},
		{"hierarchy0", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunHierarchy(ctx, state, strictCollectionDepth0)
		}},
		{"hierarchyI", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunHierarchy(ctx, state, strictCollectionDepthInfinity)
		}},
		{"dest-subtree", strictCollectionRunDestinationTree},
		{"properties0", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunProperties(ctx, state, strictCollectionDepth0)
		}},
		{"propertiesI", func(ctx context.Context, state *strictCollectionLockState) (strictCollectionResult, error) {
			return strictCollectionRunProperties(ctx, state, strictCollectionDepthInfinity)
		}},
	}
	for _, scenario := range scenarios {
		result, err := scenario.run(ctx, state)
		if err != nil {
			return err
		}
		if result == strictCollectionFailure {
			return nil
		}
		if result == strictCollectionReduced {
			if state.moves == 0 && state.lockCreations == 0 {
				return fmt.Errorf("no collection lock depth profile could be exercised at %s: %w", scenario.label, fixtures.ErrUnsupported)
			}
			t.Notef("reduced coverage: remaining collection lock scenarios were not exercised after %d moves and %d lock creations", state.moves, state.lockCreations)
			return nil
		}
	}
	t.Notef("completed collection lock depth and MOVE matrix with %d successful moves and %d lock creations", state.moves, state.lockCreations)
	return nil
}
