package groups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/url"
	"reflect"
	"sort"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

const strictReturnPreferencesCaseID = "19b.11-return-preferences-write-methods"

type strictReturnProfile struct {
	method      string
	body        []byte
	headers     map[string]string
	destination string
	readback    string
	lockToken   string
	patchType   string
}

type strictReturnObservation struct {
	stateValid          bool
	representationValid bool
	unobservable        bool
	reason              string
	notes               []string
}

type strictReturnRunState struct {
	base  *strictAlreadyRunState
	locks map[string]map[string]bool
}

func strictReturnMethods() []string {
	return []string{"POST", "PROPPATCH", "COPY", "MOVE", "PATCH", "LOCK", "UNLOCK", "DELETE", "MKCOL", "ACL"}
}

func strictReturnPatchProfile(profile *strictReturnProfile, patchType string) {
	profile.patchType = patchType
	profile.headers["Content-Type"] = patchType
	switch patchType {
	case "application/merge-patch+json":
		profile.body = []byte(`{}`)
	case "application/json-patch+json":
		profile.body = []byte(`[]`)
	default:
		profile.body = []byte(`<?xml version="1.0"?><D:patch xmlns:D="DAV:"/>`)
	}
}

func strictReturnSetup(ctx context.Context, t *harness.T, root, method, profileName, patchType string) (*strictReturnProfile, string, []string, error) {
	profile := &strictReturnProfile{method: method, headers: map[string]string{}, patchType: patchType}
	extension := ".txt"
	if method == "MKCOL" {
		extension = ""
	}
	path := root + "/" + strings.ToLower(method) + "-" + profileName + extension
	paths := []string{path}
	if method == "MKCOL" {
		profile.readback = "collection"
		t.Fixtures.Track(path)
		return profile, path, paths, nil
	}
	if err := putText(ctx, t, path, "seed"); err != nil {
		return profile, path, paths, err
	}
	switch method {
	case "POST":
		profile.body = []byte("updated")
		profile.headers["Content-Type"] = "text/plain; charset=utf-8"
		profile.readback = "get"
	case "PROPPATCH":
		if !strictSetDeadProperty(ctx, t, path, "marker", "stable") {
			return profile, path, paths, fmt.Errorf("set initial marker")
		}
		profile.body = dav.PropPatchSetBody(`<X:marker xmlns:X="` + testNamespace + `">updated</X:marker>`)
		profile.headers["Content-Type"] = "application/xml; charset=utf-8"
		profile.readback = "marker"
	case "COPY", "MOVE":
		profile.destination = path + "-destination.txt"
		paths = append(paths, profile.destination)
		t.Fixtures.Track(profile.destination)
		profile.headers["Destination"] = t.Client.Root() + "/" + profile.destination
		profile.headers["Overwrite"] = "F"
		profile.readback = "destination"
	case "PATCH":
		profile.readback = "get"
		strictReturnPatchProfile(profile, patchType)
	case "LOCK":
		profile.body = dav.LockBody("caldavtest", 120)
		profile.headers["Content-Type"] = "application/xml; charset=utf-8"
		profile.readback = "lock"
	case "UNLOCK":
		lock, err := t.Fixtures.Request(ctx, "LOCK", path, dav.LockBody("caldavtest", 120), nil)
		if err != nil {
			return profile, path, paths, err
		}
		token, ok := strictCheckLock(t, "UNLOCK return-preference fixture", lock, "exclusive", "caldavtest", "", "infinity", true)
		if !ok {
			return profile, path, paths, fmt.Errorf("UNLOCK fixture LOCK returned HTTP %d", lock.Status)
		}
		profile.lockToken = token
		profile.headers["Lock-Token"] = "<" + token + ">"
		profile.readback = "unlock"
	case "DELETE":
		profile.readback = "delete"
	case "ACL":
		profile.body = []byte(`<?xml version="1.0"?><D:acl xmlns:D="DAV:"><D:ace><D:principal><D:all/></D:principal><D:grant><D:privilege><D:read/></D:privilege></D:grant></D:ace></D:acl>`)
		profile.headers["Content-Type"] = "application/xml; charset=utf-8"
		profile.readback = "acl"
	}
	return profile, path, paths, nil
}

func strictReturnSetupTracked(ctx context.Context, t *harness.T, state *strictReturnRunState, root, method, profileName, patchType string) (*strictReturnProfile, string, []string, error) {
	profile, path, paths, err := strictReturnSetup(ctx, t, root, method, profileName, patchType)
	if err == nil && method == "UNLOCK" {
		strictReturnRecordLock(state, path, profile.lockToken)
	}
	return profile, path, paths, err
}

func strictReturnRequest(ctx context.Context, t *harness.T, profile *strictReturnProfile, path, prefer string) (*client.Response, error) {
	headers := map[string]string{}
	for name, value := range profile.headers {
		headers[name] = value
	}
	if prefer != "" {
		headers["Prefer"] = prefer
	}
	return t.Fixtures.Request(ctx, profile.method, path, profile.body, headers)
}

func strictReturnMediaTypeEqual(left, right string) bool {
	leftType, leftParams, leftErr := mime.ParseMediaType(left)
	rightType, rightParams, rightErr := mime.ParseMediaType(right)
	return leftErr == nil && rightErr == nil && strings.EqualFold(leftType, rightType) && reflect.DeepEqual(leftParams, rightParams)
}

func strictReturnXMLResponse(resp *client.Response) bool {
	mediaType, _, err := mime.ParseMediaType(resp.Headers.Get("Content-Type"))
	return err == nil && strings.Contains(strings.ToLower(mediaType), "xml")
}

func strictReturnLocationPath(t *harness.T, rawurl string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(rawurl))
	if err != nil || !parsed.IsAbs() {
		return "", false
	}
	root, err := url.Parse(t.Client.Root())
	if err != nil || parsed.Scheme != root.Scheme || parsed.Host != root.Host {
		return "", false
	}
	return strings.TrimPrefix(parsed.EscapedPath(), "/"), true
}

func strictReturnGETObservation(t *harness.T, profile *strictReturnProfile, path string, resp *client.Response, get *client.Response, expected string) strictReturnObservation {
	observation := strictReturnObservation{stateValid: true}
	if get.Status != 200 || string(get.Body) != expected {
		observation.stateValid = false
		observation.reason = fmt.Sprintf("GET returned %d/%q, want 200/%q", get.Status, get.Body, expected)
		return observation
	}
	if len(resp.Body) == 0 {
		return observation
	}
	observation.representationValid = true
	if !bytes.Equal(resp.Body, get.Body) {
		observation.representationValid = false
		observation.reason = "response body differs from current GET representation"
	}
	if !strictReturnMediaTypeEqual(resp.Headers.Get("Content-Type"), get.Headers.Get("Content-Type")) {
		observation.representationValid = false
		observation.reason = "response Content-Type differs from current GET metadata"
	}
	if profile.readback == "destination" {
		location := resp.Headers.Get("Content-Location")
		locationPath, ok := strictReturnLocationPath(t, location)
		if !ok || locationPath != profile.destination {
			observation.representationValid = false
			observation.reason = "destination representation omitted a same-origin Content-Location identifying the destination"
		}
	} else if location := resp.Headers.Get("Content-Location"); location != "" {
		locationPath, ok := strictReturnLocationPath(t, location)
		if !ok || locationPath != path {
			observation.representationValid = false
			observation.reason = "Content-Location does not identify the current target representation"
		}
	}
	for _, header := range []string{"ETag", "Last-Modified"} {
		current := get.Headers.Get(header)
		returned := resp.Headers.Get(header)
		if current != "" && returned == "" {
			observation.notes = append(observation.notes, "reduced metadata coverage: response omitted "+header)
		}
		if current != "" && returned != "" {
			mismatch := current != returned
			if header == "Last-Modified" {
				mismatch = !strictAlreadySameDate(current, returned)
			}
			if mismatch {
				observation.representationValid = false
				observation.reason = header + " differs from current GET metadata"
			}
		}
	}
	return observation
}

func strictReturnObserve(ctx context.Context, t *harness.T, state *strictReturnRunState, profile *strictReturnProfile, path string, resp *client.Response) (strictReturnObservation, error) {
	observation := strictReturnObservation{}
	switch profile.readback {
	case "get", "destination":
		readPath := path
		expected := "seed"
		if profile.method == "POST" {
			expected = "updated"
			if location := resp.Headers.Get("Location"); location != "" {
				if locationPath, ok := strictReturnLocationPath(t, location); ok {
					readPath = locationPath
				}
			}
		}
		if profile.readback == "destination" {
			readPath = profile.destination
		}
		if readPath != state.base.root && !strings.HasPrefix(readPath, state.base.root+"/") {
			observation.reason = "representation Location leaves the generated fixture root"
			return observation, nil
		}
		get, err := t.Fixtures.GET(ctx, readPath)
		if err != nil {
			return observation, err
		}
		observation = strictReturnGETObservation(t, profile, readPath, resp, get, expected)
		if profile.method == "POST" && readPath != path && len(resp.Body) > 0 {
			locationPath, locationOK := strictReturnLocationPath(t, resp.Headers.Get("Location"))
			contentPath, contentOK := strictReturnLocationPath(t, resp.Headers.Get("Content-Location"))
			if !locationOK || locationPath != readPath {
				if !contentOK || contentPath != readPath {
					observation.representationValid = false
					observation.reason = "created representation lacks Location or Content-Location identifying the created resource"
				}
			}
		}
	case "marker":
		propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, `<X:marker xmlns:X="`+testNamespace+`"/>`), map[string]string{"Depth": "0"})
		if err != nil {
			return observation, err
		}
		root, err := strictParseXML(propfind.Body)
		if err != nil || propfind.Status != 207 {
			observation.reason = "marker readback failed"
			return observation, nil
		}
		marker := strictXMLDescendant(root, testNamespace, "marker")
		observation.stateValid = marker != nil && strictXMLText(marker) == "updated"
		if !observation.stateValid {
			observation.reason = "marker was not updated"
		}
		if len(resp.Body) > 0 {
			responseRoot, err := strictParseXML(resp.Body)
			responseMarker := strictXMLDescendant(responseRoot, testNamespace, "marker")
			observation.representationValid = err == nil && strictReturnXMLResponse(resp) && responseMarker != nil && strictXMLText(responseMarker) == "updated"
			if !observation.representationValid {
				observation.reason = "response is not the current marker representation with XML metadata"
			}
		}
	case "acl":
		propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:acl/>"), map[string]string{"Depth": "0"})
		if err != nil {
			return observation, err
		}
		root, err := strictParseXML(propfind.Body)
		observation.stateValid = err == nil && propfind.Status == 207 && strictXMLDescendant(root, davNamespace, "read") != nil
		if !observation.stateValid {
			observation.reason = "ACL read grant is absent"
		}
		if len(resp.Body) > 0 {
			responseRoot, err := strictParseXML(resp.Body)
			observation.representationValid = err == nil && strictReturnXMLResponse(resp) && strictXMLDescendant(responseRoot, davNamespace, "read") != nil
			if !observation.representationValid {
				observation.reason = "response is not the current ACL representation with XML metadata"
			}
		}
	case "collection":
		propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
		if err != nil {
			return observation, err
		}
		root, err := strictParseXML(propfind.Body)
		resourceType := strictXMLDescendant(root, davNamespace, "resourcetype")
		observation.stateValid = err == nil && propfind.Status == 207 && strictXMLFirst(resourceType, davNamespace, "collection") != nil
		if !observation.stateValid {
			observation.reason = "created resource is not a collection"
		}
		if len(resp.Body) > 0 {
			responseRoot, err := strictParseXML(resp.Body)
			responseType := strictXMLDescendant(responseRoot, davNamespace, "resourcetype")
			observation.representationValid = err == nil && strictReturnXMLResponse(resp) && strictXMLFirst(responseType, davNamespace, "collection") != nil
			if !observation.representationValid {
				observation.reason = "response is not the current collection representation with XML metadata"
			}
		}
	case "lock":
		initialHeaderToken := strings.Trim(strings.TrimSpace(resp.Headers.Get("Lock-Token")), "<>")
		strictReturnRecordLock(state, path, initialHeaderToken)
		if len(resp.Body) > 0 {
			strictReturnRecordLock(state, path, dav.LockToken(resp.Body))
		}
		propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:lockdiscovery/>"), map[string]string{"Depth": "0"})
		if err != nil {
			return observation, err
		}
		tokens, ok := strictLockTokens(t, "LOCK return readback", path, propfind.Body)
		for _, token := range tokens {
			strictReturnRecordLock(state, path, token)
		}
		observation.stateValid = propfind.Status == 207 && ok && len(tokens) > 0
		if !observation.stateValid {
			observation.reason = "LOCK did not create a discoverable lock"
		}
		if len(resp.Body) > 0 && len(tokens) > 0 {
			responseToken, responseOK := strictCheckLock(t, "LOCK return representation", resp, "exclusive", "caldavtest", tokens[0], "infinity", true)
			observation.representationValid = responseOK && responseToken == tokens[0] && strictReturnXMLResponse(resp)
			if !observation.representationValid {
				observation.reason = "response lockdiscovery, Lock-Token, or XML metadata does not match current lock state"
			}
		}
	case "unlock":
		get, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return observation, err
		}
		propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:lockdiscovery/>"), map[string]string{"Depth": "0"})
		if err != nil {
			return observation, err
		}
		tokens, _ := strictLockTokens(t, "UNLOCK return readback", path, propfind.Body)
		locked := false
		for _, token := range tokens {
			if token == profile.lockToken {
				locked = true
			}
		}
		observation = strictReturnGETObservation(t, profile, path, resp, get, "seed")
		if locked {
			observation.stateValid = false
			observation.reason = "UNLOCK left the fixture lock active"
		}
	case "delete":
		get, err := t.Fixtures.GET(ctx, path)
		if err != nil {
			return observation, err
		}
		propfind, err := t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:resourcetype/>"), map[string]string{"Depth": "0"})
		if err != nil {
			return observation, err
		}
		observation.stateValid = get.Status == 404 && propfind.Status == 404
		observation.unobservable = true
		if !observation.stateValid {
			observation.reason = "DELETE left the target mapped"
		} else {
			observation.reason = "no current representation exists after DELETE"
		}
	}
	return observation, nil
}

func strictReturnRecordLock(state *strictReturnRunState, path, token string) {
	if token == "" {
		return
	}
	if state.locks[path] == nil {
		state.locks[path] = map[string]bool{}
	}
	state.locks[path][token] = true
}

func strictReturnCleanupLocks(ctx context.Context, state *strictReturnRunState) error {
	var errs []error
	paths := make([]string, 0, len(state.locks))
	for path := range state.locks {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		tokens := make([]string, 0, len(state.locks[path]))
		for token := range state.locks[path] {
			tokens = append(tokens, token)
		}
		sort.Strings(tokens)
		for _, token := range tokens {
			resp, err := state.base.t.Fixtures.Request(ctx, "UNLOCK", path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if (resp.Status < 200 || resp.Status >= 300) && resp.Status != 404 && resp.Status != 409 && resp.Status != 412 {
				errs = append(errs, fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", path, resp.Status))
			}
		}
		propfind, err := state.base.t.Fixtures.Request(ctx, "PROPFIND", path, dav.PropfindBody(false, "<D:lockdiscovery/>"), map[string]string{"Depth": "0"})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if propfind.Status == 404 {
			continue
		}
		remaining, ok := strictLockTokens(state.base.t, "cleanup lock readback", path, propfind.Body)
		if !ok || len(remaining) != 0 {
			errs = append(errs, fmt.Errorf("cleanup locks remain on %s: %v", path, remaining))
		}
	}
	return errors.Join(errs...)
}

func strictReturnEvaluate(t *harness.T, label, preference string, baseline, resp *client.Response, observation strictReturnObservation, baselineKind string) bool {
	want := strictPreferPreference{name: "return", value: preference}
	applied := strictPreferCheckApplied(t, label, resp, []strictPreferPreference{want})
	appliedWant := false
	for _, candidate := range applied {
		if strictPreferMatches(candidate, want) {
			appliedWant = true
		}
	}
	for _, note := range observation.notes {
		t.Notef("%s %s", label, note)
	}
	if !observation.stateValid {
		t.Errorf("%s successful method did not produce expected current state: %s", label, observation.reason)
		return false
	}
	if preference == "representation" && observation.unobservable {
		t.Notef("reduced coverage: %s %s", label, observation.reason)
		return false
	}
	behaviorMatch := len(resp.Body) == 0
	if preference == "representation" {
		behaviorMatch = observation.representationValid
	}
	if appliedWant && !behaviorMatch {
		reason := observation.reason
		if preference == "minimal" && len(resp.Body) > 0 {
			reason = fmt.Sprintf("response returned a %d-byte representation", len(resp.Body))
		}
		if reason == "" {
			reason = "response did not contain the current representation"
		}
		t.Errorf("%s reported return=%s but response behavior does not match current state: %s", label, preference, reason)
	}
	changed := preference == "minimal" && baselineKind != "minimal" || preference == "representation" && baselineKind != "representation"
	if !appliedWant && preference == "representation" && !behaviorMatch && baselineKind == "minimal" && len(resp.Body) > 0 {
		t.Errorf("%s changed from minimal to a representation that is not current: %s", label, observation.reason)
	}
	honored := behaviorMatch && (appliedWant || changed)
	if behaviorMatch && !honored {
		t.Notef("reduced coverage: %s behavior matches the default and Preference-Applied is absent", label)
	}
	if !behaviorMatch && !appliedWant {
		t.Notef("%s was ignored or is not observable; servers MAY ignore preferences", label)
	}
	if honored {
		strictPreferRequireVary(t, label+" baseline", baseline)
		strictPreferRequireVary(t, label, resp)
	}
	return honored
}

func strictReturnConflict(t *harness.T, label string, baseline, resp *client.Response, observation strictReturnObservation, supported map[string]bool) {
	allowed := []strictPreferPreference{{name: "return", value: "minimal"}, {name: "return", value: "representation"}}
	applied := strictPreferCheckApplied(t, label, resp, allowed)
	minimalApplied, representationApplied := false, false
	for _, preference := range applied {
		if preference.value == "minimal" {
			minimalApplied = true
		}
		if preference.value == "representation" {
			representationApplied = true
		}
	}
	if minimalApplied && representationApplied {
		t.Errorf("%s reported mutually exclusive return preferences as both applied", label)
	}
	if !observation.stateValid {
		t.Errorf("%s conflict request did not produce expected current state: %s", label, observation.reason)
	}
	if minimalApplied && len(resp.Body) != 0 {
		t.Errorf("%s reported return=minimal with a %d-byte representation", label, len(resp.Body))
	}
	if representationApplied {
		if observation.unobservable {
			t.Notef("reduced coverage: %s representation is unobservable after DELETE", label)
		} else if !observation.representationValid {
			t.Errorf("%s reported return=representation without current representation metadata: %s", label, observation.reason)
		}
	}
	if supported["minimal"] || supported["representation"] || minimalApplied || representationApplied {
		strictPreferRequireVary(t, label+" baseline", baseline)
		strictPreferRequireVary(t, label, resp)
	}
}

func runStrictReturnPreferences(ctx context.Context, t *harness.T) (runErr error) {
	base := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-11")}
	state := &strictReturnRunState{base: base, locks: map[string]map[string]bool{}}
	base.sentinel = base.root + "/sentinel.txt"
	defer func() {
		runErr = errors.Join(runErr, strictReturnCleanupLocks(ctx, state), strictAlreadyCleanup(ctx, base))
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
	for _, method := range strictReturnMethods() {
		baselineProfile, baselinePath, paths, err := strictReturnSetupTracked(ctx, t, state, base.root, method, "baseline", "application/merge-patch+json")
		if err != nil {
			return err
		}
		base.generated = append(base.generated, paths...)
		optionPath := baselinePath
		if method == "MKCOL" {
			optionPath = base.root
		}
		allowed := strictConditionAllow(ctx, t, optionPath)
		if !allowed[method] {
			t.Notef("return preferences %s not advertised on the fixture resource", method)
			continue
		}
		patchType := "application/merge-patch+json"
		if method == "PATCH" {
			options, err := t.Fixtures.Options(ctx, optionPath)
			if err != nil {
				return err
			}
			formats, err := advertisedPatchMediaTypes(options.Headers)
			if err != nil {
				t.Errorf("PATCH return-preference Accept-Patch: %v", err)
				continue
			}
			if len(formats) == 0 {
				t.Notef("SHOULD: PATCH-capable resource omitted Accept-Patch; return profile is reduced")
				continue
			}
			patchType = formats[0].value
			strictReturnPatchProfile(baselineProfile, patchType)
		}
		baseline, err := strictReturnRequest(ctx, t, baselineProfile, baselinePath, "")
		if err != nil {
			return err
		}
		strictNoteStatus(t, method+" baseline", baseline)
		if baseline.Status < 200 || baseline.Status >= 300 {
			t.Notef("return preferences %s normal control returned HTTP %d; method profile is reduced", method, baseline.Status)
			continue
		}
		baselineObservation, err := strictReturnObserve(ctx, t, state, baselineProfile, baselinePath, baseline)
		if err != nil {
			return err
		}
		if !baselineObservation.stateValid {
			t.Notef("return preferences %s baseline state is inconclusive: %s", method, baselineObservation.reason)
			continue
		}
		baselineKind := strictPreferBodyKind(baseline)
		supported := map[string]bool{}
		for _, preference := range []string{"minimal", "representation"} {
			profile, path, paths, err := strictReturnSetupTracked(ctx, t, state, base.root, method, preference, patchType)
			if err != nil {
				return err
			}
			base.generated = append(base.generated, paths...)
			resp, err := strictReturnRequest(ctx, t, profile, path, "return="+preference)
			if err != nil {
				return err
			}
			if !strictPreferSuccess(t, method+" "+preference, resp) {
				continue
			}
			observation, err := strictReturnObserve(ctx, t, state, profile, path, resp)
			if err != nil {
				return err
			}
			supported[preference] = strictReturnEvaluate(t, method+" "+preference, preference, baseline, resp, observation, baselineKind)
		}
		profile, path, paths, err := strictReturnSetupTracked(ctx, t, state, base.root, method, "conflict", patchType)
		if err != nil {
			return err
		}
		base.generated = append(base.generated, paths...)
		resp, err := strictReturnRequest(ctx, t, profile, path, "return=minimal, return=representation, caldavtest-unknown")
		if err != nil {
			return err
		}
		if strictPreferSuccess(t, method+" conflict", resp) {
			observation, err := strictReturnObserve(ctx, t, state, profile, path, resp)
			if err != nil {
				return err
			}
			strictReturnConflict(t, method+" conflict", baseline, resp, observation, supported)
		}
		t.Notef("return preference support %s minimal=%t representation=%t", method, supported["minimal"], supported["representation"])
	}
	return nil
}
