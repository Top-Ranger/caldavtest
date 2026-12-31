package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictUnmappedLockCaseID = "19b.18-unmapped-lock-empty-resource"

type strictUnmappedResult int

const (
	strictUnmappedSuccess strictUnmappedResult = iota
	strictUnmappedReduced
	strictUnmappedFailure
)

type strictUnmappedProfile string

const (
	strictUnmappedLockedEmpty strictUnmappedProfile = "locked empty resource"
	strictUnmappedLockNull    strictUnmappedProfile = "deprecated lock-null resource"
)

type strictUnmappedLockState struct {
	base        *strictAlreadyRunState
	locks       map[string]map[string]bool
	profiles    map[string]strictUnmappedProfile
	live        map[string]bool
	creations   int
	lockedEmpty int
	lockNull    int
	preventions int
}

func strictUnmappedTrackToken(state *strictUnmappedLockState, path, token string) {
	if token == "" {
		return
	}
	if state.locks[path] == nil {
		state.locks[path] = map[string]bool{}
	}
	state.locks[path][token] = true
}

func strictUnmappedResponseToken(response *client.Response) string {
	if token := dav.LockToken(response.Body); token != "" {
		return token
	}
	return strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
}

func strictUnmappedCreate(ctx context.Context, state *strictUnmappedLockState, path, label string) (string, strictUnmappedResult, error) {
	t := state.base.t
	headers := map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8", "Timeout": "Second-120"}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", path, strictClass2LockBody("exclusive", `<D:owner><D:href>urn:example:unmapped</D:href></D:owner>`), headers)
	if err != nil {
		return "", strictUnmappedFailure, err
	}
	strictNoteStatus(t, label, response)
	strictUnmappedTrackToken(state, path, strictUnmappedResponseToken(response))
	if response.Status != http.StatusCreated {
		switch response.Status {
		case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusNotImplemented:
			t.Notef("reduced coverage: %s returned HTTP %d", label, response.Status)
			return "", strictUnmappedReduced, nil
		default:
			t.Errorf("%s returned HTTP %d, want 201 for an unmapped URL", label, response.Status)
			return "", strictUnmappedFailure, nil
		}
	}
	actives, ok := strictClass2ResponseActives(t, label, response)
	if !ok {
		return "", strictUnmappedFailure, nil
	}
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	if token == "" {
		t.Errorf("%s omitted the Lock-Token response header", label)
		return "", strictUnmappedFailure, nil
	}
	if !strictClass2TokenURI(token) {
		t.Errorf("%s lock token %q is not an absolute non-DAV URI", label, token)
		return "", strictUnmappedFailure, nil
	}
	if len(actives) != 1 {
		t.Errorf("%s lockdiscovery has %d activelock elements, want exactly 1", label, len(actives))
		return "", strictUnmappedFailure, nil
	}
	active := actives[0]
	if active.token != token {
		t.Errorf("%s Lock-Token header %q does not match activelock token %q", label, token, active.token)
		return "", strictUnmappedFailure, nil
	}
	if !active.write {
		t.Errorf("%s activelock is not a write lock", label)
		return "", strictUnmappedFailure, nil
	}
	if active.scope != "exclusive" {
		t.Errorf("%s activelock scope = %q, want exclusive", label, active.scope)
		return "", strictUnmappedFailure, nil
	}
	if active.depth != "0" {
		t.Errorf("%s activelock depth = %q, want 0", label, active.depth)
		return "", strictUnmappedFailure, nil
	}
	strictUnmappedTrackToken(state, path, token)
	strictUnmappedTrackToken(state, path, active.token)
	return token, strictUnmappedSuccess, nil
}

func strictUnmappedProfileFromResponse(t *harness.T, label string, response *client.Response) (strictUnmappedProfile, bool) {
	switch response.Status {
	case http.StatusNoContent:
		if len(response.Body) != 0 {
			t.Errorf("%s returned 204 with a nonempty body", label)
			return "", false
		}
		return strictUnmappedLockedEmpty, true
	case http.StatusOK:
		length := strings.TrimSpace(response.Headers.Get("Content-Length"))
		parsed, err := strconv.ParseInt(length, 10, 64)
		if len(response.Body) != 0 || err != nil || parsed != 0 {
			t.Errorf("%s returned HTTP 200 with body %q and Content-Length %q, want an empty body and Content-Length 0", label, response.Body, length)
			return "", false
		}
		return strictUnmappedLockedEmpty, true
	case http.StatusNotFound, http.StatusMethodNotAllowed:
		return strictUnmappedLockNull, true
	default:
		t.Errorf("%s returned HTTP %d, want 204, 200 with Content-Length 0, or lock-null 404/405", label, response.Status)
		return "", false
	}
}

func strictUnmappedGetProfile(ctx context.Context, state *strictUnmappedLockState, path, label string) (strictUnmappedProfile, strictUnmappedResult, error) {
	response, err := state.base.t.Fixtures.GET(ctx, path)
	if err != nil {
		return "", strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label, response)
	profile, ok := strictUnmappedProfileFromResponse(state.base.t, label, response)
	if !ok {
		return "", strictUnmappedFailure, nil
	}
	return profile, strictUnmappedSuccess, nil
}

func strictUnmappedProperties(ctx context.Context, state *strictUnmappedLockState, path, label, token string, regular bool) (strictUnmappedResult, error) {
	t := state.base.t
	body := dav.PropfindBody(false, `<D:resourcetype/>`, `<D:supportedlock/>`, `<D:lockdiscovery/>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", path, body, map[string]string{"Depth": "0"})
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s PROPFIND returned HTTP %d, want 207", label, response.Status)
		return strictUnmappedFailure, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus XML: %v", label, err)
		return strictUnmappedFailure, nil
	}
	resource := strictXMLResponse(root, path)
	if resource == nil {
		t.Errorf("%s multistatus omitted the exact resource response", label)
		return strictUnmappedFailure, nil
	}
	valid := true
	resourceType := strictXMLProperty(resource, davNamespace, "resourcetype", 200)
	if regular && resourceType == nil {
		t.Errorf("%s omitted successful DAV:resourcetype", label)
		valid = false
	} else if resourceType != nil && strictXMLFirst(resourceType, davNamespace, "collection") != nil {
		t.Errorf("%s DAV:resourcetype identifies a collection, want a non-collection", label)
		valid = false
	} else if !regular && resourceType == nil {
		t.Notef("%s lock-null DAV:resourcetype is undefined; non-collection property comparison is reduced", label)
	}
	if strictXMLProperty(resource, davNamespace, "supportedlock", 200) == nil {
		t.Errorf("%s omitted successful DAV:supportedlock", label)
		valid = false
	}
	discovery := strictXMLProperty(resource, davNamespace, "lockdiscovery", 200)
	if discovery == nil {
		t.Errorf("%s omitted successful DAV:lockdiscovery", label)
		return strictUnmappedFailure, nil
	}
	activeNodes := strictXMLChildren(discovery, davNamespace, "activelock")
	if token == "" {
		if len(activeNodes) != 0 {
			t.Errorf("%s lockdiscovery retains %d activelock elements after UNLOCK, want 0", label, len(activeNodes))
			valid = false
		}
		if !valid {
			return strictUnmappedFailure, nil
		}
		return strictUnmappedSuccess, nil
	}
	if len(activeNodes) != 1 {
		t.Errorf("%s lockdiscovery has %d activelock elements, want exactly 1", label, len(activeNodes))
		return strictUnmappedFailure, nil
	}
	active := strictClass2ParseActive(activeNodes[0])
	if active.token != token {
		t.Errorf("%s activelock token = %q, want %q", label, active.token, token)
		valid = false
	}
	if !active.write || active.scope != "exclusive" || active.depth != "0" {
		t.Errorf("%s activelock write/scope/depth = %t/%q/%q, want true/exclusive/0", label, active.write, active.scope, active.depth)
		valid = false
	}
	if !valid {
		return strictUnmappedFailure, nil
	}
	return strictUnmappedSuccess, nil
}

func strictUnmappedNormalizedMembers(hrefs []string) []string {
	members := strictExtendedMKCOLMemberSet(hrefs)
	sort.Strings(members)
	return members
}

func strictUnmappedMembers(ctx context.Context, state *strictUnmappedLockState, target, label string, present bool) (strictUnmappedResult, error) {
	t := state.base.t
	root := state.base.root
	response, err := t.Fixtures.Request(ctx, "PROPFIND", root, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "1"})
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s returned HTTP %d, want 207", label, response.Status)
		return strictUnmappedFailure, nil
	}
	rootXML, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus XML: %v", label, err)
		return strictUnmappedFailure, nil
	}
	var hrefs []string
	for _, item := range strictXMLChildren(rootXML, davNamespace, "response") {
		hrefs = append(hrefs, strictXMLText(strictXMLFirst(item, davNamespace, "href")))
	}
	expected := append([]string(nil), state.base.baseline.Members...)
	for path, live := range state.live {
		if live {
			expected = append(expected, path)
		}
	}
	if present && !state.live[target] {
		expected = append(expected, target)
	}
	actualNormalized := strictUnmappedNormalizedMembers(hrefs)
	expectedNormalized := strictUnmappedNormalizedMembers(expected)
	if !reflect.DeepEqual(actualNormalized, expectedNormalized) {
		t.Errorf("%s members = %v, want %v", label, actualNormalized, expectedNormalized)
		return strictUnmappedFailure, nil
	}
	return strictUnmappedSuccess, nil
}

func strictUnmappedPrepare(ctx context.Context, state *strictUnmappedLockState, path, label string) (string, strictUnmappedProfile, strictUnmappedResult, error) {
	token, result, err := strictUnmappedCreate(ctx, state, path, label+" LOCK")
	if err != nil || result != strictUnmappedSuccess {
		return "", "", result, err
	}
	profile, result, err := strictUnmappedGetProfile(ctx, state, path, label+" classification GET")
	if err != nil || result != strictUnmappedSuccess {
		return token, "", result, err
	}
	state.profiles[path] = profile
	state.creations++
	if profile == strictUnmappedLockedEmpty {
		state.lockedEmpty++
		state.base.t.Notef("%s classified as a locked empty resource", label)
	} else {
		state.lockNull++
		state.base.t.Notef("%s classified as a deprecated lock-null resource; MKCOL and locked-empty-only assertions are omitted", label)
	}
	regular := profile == strictUnmappedLockedEmpty
	result, err = strictUnmappedProperties(ctx, state, path, label+" initial properties", token, regular)
	if err != nil || result != strictUnmappedSuccess {
		return token, profile, result, err
	}
	state.live[path] = true
	result, err = strictUnmappedMembers(ctx, state, path, label+" parent membership", true)
	return token, profile, result, err
}

func strictUnmappedUnlock(ctx context.Context, state *strictUnmappedLockState, path, token, label string) (strictUnmappedResult, error) {
	response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label, response)
	if response.Status != http.StatusNoContent {
		state.base.t.Errorf("%s returned HTTP %d, want 204", label, response.Status)
		return strictUnmappedFailure, nil
	}
	delete(state.locks[path], token)
	return strictUnmappedSuccess, nil
}

func strictUnmappedAbsentPropfind(ctx context.Context, state *strictUnmappedLockState, path, label string) (strictUnmappedResult, error) {
	response, err := state.base.t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<D:resourcetype/>`), map[string]string{"Depth": "0"})
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label, response)
	if response.Status != http.StatusNotFound {
		state.base.t.Errorf("%s returned HTTP %d, want 404 for an unmapped URL", label, response.Status)
		return strictUnmappedFailure, nil
	}
	return strictUnmappedSuccess, nil
}

func strictUnmappedRunEmpty(ctx context.Context, state *strictUnmappedLockState, path string) (strictUnmappedResult, error) {
	label := "19b.18 locked-empty persistence"
	token, profile, result, err := strictUnmappedPrepare(ctx, state, path, label)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	if profile == strictUnmappedLockedEmpty {
		response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "MKCOL", path, nil, map[string]string{"If": "(<" + token + ">)"})
		if err != nil {
			return strictUnmappedFailure, err
		}
		strictNoteStatus(state.base.t, label+" token-submitted MKCOL", response)
		if response.Status >= 200 && response.Status < 300 {
			state.base.t.Errorf("%s token-submitted MKCOL returned HTTP %d and converted the locked empty resource", label, response.Status)
			return strictUnmappedFailure, nil
		}
		state.base.t.Notef("%s token-submitted MKCOL was rejected with HTTP %d", label, response.Status)
		current, result, err := strictUnmappedGetProfile(ctx, state, path, label+" post-MKCOL GET")
		if err != nil || result != strictUnmappedSuccess {
			return result, err
		}
		if current != profile {
			state.base.t.Errorf("%s profile changed from %q to %q after rejected MKCOL", label, profile, current)
			return strictUnmappedFailure, nil
		}
		result, err = strictUnmappedProperties(ctx, state, path, label+" post-MKCOL properties", token, true)
		if err != nil || result != strictUnmappedSuccess {
			return result, err
		}
		result, err = strictUnmappedMembers(ctx, state, path, label+" post-MKCOL membership", true)
		if err != nil || result != strictUnmappedSuccess {
			return result, err
		}
	} else {
		state.base.t.Notef("reduced coverage: %s omits MKCOL for the deprecated lock-null interoperable subset", label)
	}
	result, err = strictUnmappedUnlock(ctx, state, path, token, label+" UNLOCK")
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	response, err := state.base.t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label+" post-UNLOCK GET", response)
	if response.Status == http.StatusNotFound || response.Status == http.StatusMethodNotAllowed {
		if profile == strictUnmappedLockedEmpty {
			state.base.t.Notef("SHOULD: %s disappeared after UNLOCK instead of persisting as an empty resource", label)
		} else {
			state.base.t.Notef("%s lock-null resource was removed when its lock went away", label)
		}
		result, err = strictUnmappedAbsentPropfind(ctx, state, path, label+" post-UNLOCK absence PROPFIND")
		if err != nil || result != strictUnmappedSuccess {
			return result, err
		}
		state.live[path] = false
		return strictUnmappedMembers(ctx, state, path, label+" post-removal membership", false)
	}
	current, ok := strictUnmappedProfileFromResponse(state.base.t, label+" post-UNLOCK GET", response)
	if !ok {
		return strictUnmappedFailure, nil
	}
	if current != profile {
		if profile == strictUnmappedLockNull && current == strictUnmappedLockedEmpty {
			state.base.t.Notef("%s deprecated lock-null resource persisted and became readable after UNLOCK; profile deviation recorded and property comparisons are reduced", label)
			return strictUnmappedMembers(ctx, state, path, label+" post-UNLOCK membership", true)
		}
		state.base.t.Errorf("%s profile changed from %q to %q after UNLOCK", label, profile, current)
		return strictUnmappedFailure, nil
	} else {
		state.base.t.Notef("%s persisted after UNLOCK", label)
	}
	result, err = strictUnmappedProperties(ctx, state, path, label+" post-UNLOCK properties", "", profile == strictUnmappedLockedEmpty)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	return strictUnmappedMembers(ctx, state, path, label+" post-UNLOCK membership", true)
}

func strictUnmappedReadContent(ctx context.Context, state *strictUnmappedLockState, path, label, wantBody, wantType string) (strictUnmappedResult, error) {
	response, err := state.base.t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label, response)
	if response.Status != http.StatusOK {
		state.base.t.Errorf("%s returned HTTP %d, want 200", label, response.Status)
		return strictUnmappedFailure, nil
	}
	if string(response.Body) != wantBody {
		state.base.t.Errorf("%s body = %q, want %q", label, response.Body, wantBody)
		return strictUnmappedFailure, nil
	}
	contentType := response.Headers.Get("Content-Type")
	if !strictAlreadySameMediaType(contentType, wantType) {
		state.base.t.Errorf("%s Content-Type = %q, want %q", label, contentType, wantType)
		return strictUnmappedFailure, nil
	}
	return strictUnmappedSuccess, nil
}

func strictUnmappedRunPut(ctx context.Context, state *strictUnmappedLockState, path string) (strictUnmappedResult, error) {
	label := "19b.18 token-submitted PUT"
	token, profile, result, err := strictUnmappedPrepare(ctx, state, path, label)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	content := []byte("content supplied after unmapped LOCK")
	contentType := "text/plain; charset=utf-8"
	response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "PUT", path, []byte("must not be written"), map[string]string{"Content-Type": contentType})
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label+" without token", response)
	if response.Status >= 200 && response.Status < 300 {
		state.base.t.Errorf("%s PUT without the lock token returned HTTP %d", label, response.Status)
		return strictUnmappedFailure, nil
	}
	state.base.t.Notef("%s PUT without the lock token was rejected with HTTP %d", label, response.Status)
	current, result, err := strictUnmappedGetProfile(ctx, state, path, label+" post-refusal GET")
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	if current != profile {
		state.base.t.Errorf("%s profile changed from %q to %q after tokenless PUT rejection", label, profile, current)
		return strictUnmappedFailure, nil
	}
	result, err = strictUnmappedProperties(ctx, state, path, label+" post-refusal properties", token, profile == strictUnmappedLockedEmpty)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	response, err = state.base.t.Fixtures.RequestNoRedirect(ctx, "PUT", path, content, map[string]string{"Content-Type": contentType, "If": "(<" + token + ">)"})
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label+" with token", response)
	switch response.Status {
	case http.StatusOK, http.StatusCreated, http.StatusNoContent:
		state.base.t.Notef("%s token-submitted PUT returned HTTP %d", label, response.Status)
	default:
		state.base.t.Errorf("%s token-submitted PUT returned HTTP %d, want 200, 201, or 204", label, response.Status)
		return strictUnmappedFailure, nil
	}
	result, err = strictUnmappedReadContent(ctx, state, path, label+" content readback", string(content), contentType)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	result, err = strictUnmappedProperties(ctx, state, path, label+" converted properties", token, true)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	result, err = strictUnmappedMembers(ctx, state, path, label+" converted membership", true)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	result, err = strictUnmappedUnlock(ctx, state, path, token, label+" UNLOCK")
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	result, err = strictUnmappedReadContent(ctx, state, path, label+" post-UNLOCK content", string(content), contentType)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	result, err = strictUnmappedProperties(ctx, state, path, label+" post-UNLOCK properties", "", true)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	return strictUnmappedMembers(ctx, state, path, label+" post-UNLOCK membership", true)
}

func strictUnmappedPrevent(ctx context.Context, state *strictUnmappedLockState, path string) (strictUnmappedResult, error) {
	label := "19b.18 If-Match star prevention"
	headers := map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8", "If-Match": "*"}
	response, err := state.base.t.Fixtures.RequestNoRedirect(ctx, "LOCK", path, strictClass2LockBody("exclusive", ""), headers)
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label, response)
	strictUnmappedTrackToken(state, path, strictUnmappedResponseToken(response))
	if response.Status >= 200 && response.Status < 300 {
		state.base.t.Errorf("%s LOCK returned HTTP %d and was allowed to create a resource despite If-Match: *", label, response.Status)
		return strictUnmappedFailure, nil
	}
	state.base.t.Notef("%s LOCK was rejected with HTTP %d", label, response.Status)
	get, err := state.base.t.Fixtures.GET(ctx, path)
	if err != nil {
		return strictUnmappedFailure, err
	}
	strictNoteStatus(state.base.t, label+" absence GET", get)
	if get.Status != http.StatusNotFound && get.Status != http.StatusMethodNotAllowed {
		state.base.t.Errorf("%s absence GET returned HTTP %d, want 404 or 405", label, get.Status)
		return strictUnmappedFailure, nil
	}
	result, err := strictUnmappedAbsentPropfind(ctx, state, path, label+" absence PROPFIND")
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	result, err = strictUnmappedMembers(ctx, state, path, label+" unchanged membership", false)
	if err != nil || result != strictUnmappedSuccess {
		return result, err
	}
	state.preventions++
	return strictUnmappedSuccess, nil
}

func strictUnmappedCleanup(ctx context.Context, state *strictUnmappedLockState) error {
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

func strictUnmappedHandleReduced(state *strictUnmappedLockState, label string) error {
	if state.creations == 0 {
		return fmt.Errorf("no unmapped URL LOCK profile could be exercised: %s: %w", label, fixtures.ErrUnsupported)
	}
	state.base.t.Notef("reduced coverage: remaining unmapped URL profiles were not exercised after %d successful creations", state.creations)
	return nil
}

func runStrictUnmappedLock(ctx context.Context, t *harness.T) (runErr error) {
	base := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-18")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictUnmappedLockState{base: base, locks: map[string]map[string]bool{}, profiles: map[string]strictUnmappedProfile{}, live: map[string]bool{}}
	defer func() {
		runErr = errors.Join(runErr, strictUnmappedCleanup(ctx, state))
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
	strictNoteStatus(t, "19b.18 parent OPTIONS", options)
	if options.Status < 200 || options.Status >= 300 || !strictHeaderToken(options.Headers, "DAV", "1") || !strictHeaderToken(options.Headers, "DAV", "2") {
		return fmt.Errorf("parent OPTIONS returned HTTP %d with DAV %q, want Class 1 and Class 2: %w", options.Status, options.Headers.Get("DAV"), fixtures.ErrUnsupported)
	}
	if !strictHeaderToken(options.Headers, "Allow", "LOCK") {
		t.Notef("19b.18 parent OPTIONS Allow omits LOCK; direct unmapped URL probing continues")
	}
	paths := []string{base.root + "/empty.txt", base.root + "/put.txt", base.root + "/prevent.txt"}
	for _, path := range paths {
		preflight, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return err
		}
		if preflight.Status != http.StatusNotFound {
			return fmt.Errorf("fixtures: unmapped target %s preflight returned HTTP %d", path, preflight.Status)
		}
		base.generated = append(base.generated, path)
		t.Fixtures.Track(path)
	}
	result, err := strictUnmappedRunEmpty(ctx, state, paths[0])
	if err != nil {
		return err
	}
	if result == strictUnmappedFailure {
		return nil
	}
	if result == strictUnmappedReduced {
		return strictUnmappedHandleReduced(state, "locked-empty persistence LOCK")
	}
	result, err = strictUnmappedRunPut(ctx, state, paths[1])
	if err != nil {
		return err
	}
	if result == strictUnmappedFailure {
		return nil
	}
	if result == strictUnmappedReduced {
		return strictUnmappedHandleReduced(state, "token-submitted PUT LOCK")
	}
	result, err = strictUnmappedPrevent(ctx, state, paths[2])
	if err != nil {
		return err
	}
	if result == strictUnmappedFailure {
		return nil
	}
	t.Notef("completed unmapped URL matrix with %d creations (%d locked empty, %d lock-null) and %d If-Match prevention", state.creations, state.lockedEmpty, state.lockNull, state.preventions)
	return nil
}
