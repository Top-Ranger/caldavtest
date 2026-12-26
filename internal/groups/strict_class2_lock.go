package groups

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

const strictClass2LockCaseID = "19b.17-class-2-lock-capability-matrix"

type strictClass2Result int

const (
	strictClass2Success strictClass2Result = iota
	strictClass2Reduced
	strictClass2Failure
)

type strictClass2LockDetails struct {
	token    string
	path     string
	scope    string
	ownerXML string
	timeout  string
}

type strictClass2ActiveLock struct {
	token    string
	scope    string
	depth    string
	timeout  string
	owner    *strictXMLNode
	lockroot string
	write    bool
}

type strictClass2Resource struct {
	name       string
	path       string
	collection bool
	available  bool
}

type strictClass2LockState struct {
	base      *strictAlreadyRunState
	locks     map[string]map[string]bool
	details   map[string]strictClass2LockDetails
	tokens    map[string]bool
	supported map[string]map[string]bool
	creations int
	refreshes int
	conflicts int
}

func strictClass2LockBody(scope, ownerXML string) []byte {
	return []byte(`<?xml version="1.0" encoding="utf-8"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:` + scope + `/></D:lockscope><D:locktype><D:write/></D:locktype>` + ownerXML + `</D:lockinfo>`)
}

func strictClass2HeaderToken(value string) string {
	value = strings.TrimSpace(value)
	value = strings.TrimPrefix(value, "<")
	value = strings.TrimSuffix(value, ">")
	return strings.TrimSpace(value)
}

func strictClass2TokenURI(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || !parsed.IsAbs() || parsed.Scheme == "" || strings.EqualFold(parsed.Scheme, "dav") {
		return false
	}
	return parsed.Opaque != "" || parsed.Host != "" || parsed.Path != ""
}

func strictClass2TimeoutValue(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "Infinite" {
		return value, true
	}
	seconds, ok := strings.CutPrefix(value, "Second-")
	if !ok {
		return "", false
	}
	parsed, err := strconv.ParseUint(seconds, 10, 32)
	if err != nil || parsed == 0 {
		return "", false
	}
	return value, true
}

func strictClass2SameHref(left, right string) bool {
	normalize := func(value string) string {
		value = strictHrefPath(value)
		if !strings.HasPrefix(value, "/") {
			value = "/" + value
		}
		return value
	}
	return normalize(left) == normalize(right)
}

func strictClass2CanonicalXMLNode(node *strictXMLNode) *strictXMLNode {
	if node == nil {
		return nil
	}
	clone := *node
	clone.Attr = nil
	for _, attribute := range node.Attr {
		if attribute.Name.Space == "xmlns" || attribute.Name.Space == "" && attribute.Name.Local == "xmlns" {
			continue
		}
		clone.Attr = append(clone.Attr, attribute)
	}
	clone.Children = nil
	for _, child := range node.Children {
		clone.Children = append(clone.Children, strictClass2CanonicalXMLNode(child))
	}
	return &clone
}

func strictClass2OwnerCanonical(ownerXML string) (string, error) {
	if ownerXML == "" {
		return "", nil
	}
	root, err := strictParseXML([]byte(`<D:wrapper xmlns:D="DAV:">` + ownerXML + `</D:wrapper>`))
	if err != nil {
		return "", err
	}
	owner := strictXMLFirst(root, davNamespace, "owner")
	if owner == nil {
		return "", fmt.Errorf("owner XML has no DAV:owner root")
	}
	return strictLiveCanonical(strictClass2CanonicalXMLNode(owner)), nil
}

func strictClass2ParseActive(node *strictXMLNode) strictClass2ActiveLock {
	active := strictClass2ActiveLock{owner: strictXMLFirst(node, davNamespace, "owner")}
	active.write = strictXMLFirst(strictXMLFirst(node, davNamespace, "locktype"), davNamespace, "write") != nil
	lockscope := strictXMLFirst(node, davNamespace, "lockscope")
	exclusive := strictXMLFirst(lockscope, davNamespace, "exclusive") != nil
	shared := strictXMLFirst(lockscope, davNamespace, "shared") != nil
	if exclusive && !shared {
		active.scope = "exclusive"
	} else if shared && !exclusive {
		active.scope = "shared"
	} else {
		active.scope = "invalid"
	}
	active.depth = strictXMLText(strictXMLFirst(node, davNamespace, "depth"))
	active.timeout = strictXMLText(strictXMLFirst(node, davNamespace, "timeout"))
	active.token = strictXMLText(strictXMLFirst(strictXMLFirst(node, davNamespace, "locktoken"), davNamespace, "href"))
	active.lockroot = strictXMLText(strictXMLFirst(strictXMLFirst(node, davNamespace, "lockroot"), davNamespace, "href"))
	return active
}

func strictClass2CheckActive(t *harness.T, label, path string, active strictClass2ActiveLock, expected strictClass2LockDetails, requireToken bool) bool {
	valid := true
	if !active.write {
		t.Errorf("%s activelock is not a write lock", label)
		valid = false
	}
	if active.scope != expected.scope {
		t.Errorf("%s activelock scope = %q, want %q", label, active.scope, expected.scope)
		valid = false
	}
	if active.depth != "0" {
		t.Errorf("%s activelock depth = %q, want 0", label, active.depth)
		valid = false
	}
	if requireToken && active.token != expected.token {
		t.Errorf("%s activelock token = %q, want %q", label, active.token, expected.token)
		valid = false
	}
	if expected.ownerXML != "" {
		if active.owner == nil {
			t.Notef("%s owner information was omitted; owner-preservation coverage is reduced", label)
		} else {
			expectedOwner, err := strictClass2OwnerCanonical(expected.ownerXML)
			if err != nil {
				t.Errorf("%s invalid owner fixture: %v", label, err)
				valid = false
			} else if strictLiveCanonical(strictClass2CanonicalXMLNode(active.owner)) != expectedOwner {
				t.Errorf("%s owner XML was altered", label)
				valid = false
			}
		}
	} else if active.owner != nil {
		t.Notef("%s server selected owner XML %s", label, strictLiveCanonical(strictClass2CanonicalXMLNode(active.owner)))
	}
	if active.timeout == "" {
		t.Notef("%s activelock omitted the optional timeout element", label)
	} else if _, ok := strictClass2TimeoutValue(active.timeout); !ok {
		t.Errorf("%s activelock has invalid timeout %q", label, active.timeout)
		valid = false
	}
	if active.lockroot == "" {
		t.Notef("SHOULD: %s omitted DAV:lockroot", label)
	} else if !strictClass2SameHref(active.lockroot, path) {
		t.Errorf("%s lockroot = %q, want %q", label, active.lockroot, path)
		valid = false
	}
	return valid
}

func strictClass2ResponseTimeout(t *harness.T, label string, response *client.Response, active strictClass2ActiveLock) bool {
	header := strings.TrimSpace(response.Headers.Get("Time-Out"))
	if header == "" {
		header = strings.TrimSpace(response.Headers.Get("Timeout"))
		if header != "" {
			t.Notef("%s Time-Out spelling was omitted; alternate Timeout response header recorded as %q", label, header)
		}
	}
	if header == "" {
		t.Errorf("%s omitted the Class 2 Time-Out response header", label)
		return false
	}
	t.Notef("%s server selected response timeout %q", label, header)
	if active.timeout != "" && header != strings.TrimSpace(active.timeout) {
		t.Errorf("%s Time-Out response header %q differs from activelock timeout %q", label, header, active.timeout)
		return false
	}
	if active.timeout == "" {
		t.Notef("%s timeout comparison is reduced because activelock omitted its timeout element", label)
	}
	return true
}

func strictClass2ResponseActives(t *harness.T, label string, response *client.Response) ([]strictClass2ActiveLock, bool) {
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed lockdiscovery XML: %v", label, err)
		return nil, false
	}
	if root == nil || root.Name.Space != davNamespace || root.Name.Local != "prop" {
		t.Errorf("%s LOCK response root is not DAV:prop", label)
		return nil, false
	}
	discovery := strictXMLFirst(root, davNamespace, "lockdiscovery")
	if discovery == nil {
		t.Errorf("%s LOCK response omitted DAV:lockdiscovery", label)
		return nil, false
	}
	var actives []strictClass2ActiveLock
	for _, node := range strictXMLChildren(discovery, davNamespace, "activelock") {
		actives = append(actives, strictClass2ParseActive(node))
	}
	return actives, true
}

func strictClass2TrackToken(state *strictClass2LockState, path, token string) {
	if token == "" {
		return
	}
	if state.locks[path] == nil {
		state.locks[path] = map[string]bool{}
	}
	state.locks[path][token] = true
}

func strictClass2Create(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource, scope, ownerXML, timeout, label string) (string, strictClass2Result, error) {
	t := state.base.t
	headers := map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"}
	if timeout != "" {
		headers["Timeout"] = timeout
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", resource.path, strictClass2LockBody(scope, ownerXML), headers)
	if err != nil {
		return "", strictClass2Failure, err
	}
	strictNoteStatus(t, label, response)
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusLocked, http.StatusNotImplemented:
		t.Notef("reduced coverage: %s LOCK returned HTTP %d", label, response.Status)
		return "", strictClass2Reduced, nil
	}
	if response.Status != 200 {
		t.Errorf("%s LOCK returned HTTP %d, want 200", label, response.Status)
		return "", strictClass2Failure, nil
	}
	actives, ok := strictClass2ResponseActives(t, label, response)
	if !ok {
		return "", strictClass2Failure, nil
	}
	valid := true
	token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
	if token == "" {
		t.Errorf("%s LOCK creation omitted the Lock-Token response header", label)
		valid = false
		if len(actives) == 1 {
			token = actives[0].token
		}
	}
	if token == "" {
		return "", strictClass2Failure, nil
	}
	strictClass2TrackToken(state, resource.path, token)
	if state.tokens[token] {
		t.Errorf("%s reused lock token URI %q for a new lock", label, token)
		return token, strictClass2Failure, nil
	}
	state.tokens[token] = true
	details := strictClass2LockDetails{token: token, path: resource.path, scope: scope, ownerXML: ownerXML}
	state.details[token] = details
	if !strictClass2TokenURI(token) {
		t.Errorf("%s lock token %q is not an absolute non-DAV URI", label, token)
		return token, strictClass2Failure, nil
	}
	var selected *strictClass2ActiveLock
	for index := range actives {
		if actives[index].token == token {
			selected = &actives[index]
			break
		}
	}
	if selected == nil {
		t.Errorf("%s LOCK header token %q does not match the lockdiscovery activelock", label, token)
		return token, strictClass2Failure, nil
	}
	valid = strictClass2CheckActive(t, label, resource.path, *selected, details, true) && valid
	if !strictClass2ResponseTimeout(t, label, response, *selected) {
		valid = false
	}
	if !state.supported[resource.path][scope] {
		t.Errorf("%s successful %s lock is absent from DAV:supportedlock", label, scope)
		valid = false
	}
	if selected.timeout != "" {
		details.timeout, _ = strictClass2TimeoutValue(selected.timeout)
		state.details[token] = details
	}
	if !valid {
		return token, strictClass2Failure, nil
	}
	state.creations++
	return token, strictClass2Success, nil
}

func strictClass2Refresh(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource, token, timeout, label string) (strictClass2Result, error) {
	t := state.base.t
	details := state.details[token]
	headers := map[string]string{"If": "(<" + token + ">)", "Depth": "infinity"}
	if timeout != "" {
		headers["Timeout"] = timeout
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", resource.path, nil, headers)
	if err != nil {
		return strictClass2Failure, err
	}
	strictNoteStatus(t, label, response)
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusLocked, http.StatusNotImplemented:
		t.Notef("reduced coverage: %s refresh returned HTTP %d", label, response.Status)
		return strictClass2Reduced, nil
	}
	if response.Status != 200 {
		t.Errorf("%s refresh returned HTTP %d, want 200", label, response.Status)
		return strictClass2Failure, nil
	}
	if response.Headers.Get("Lock-Token") != "" {
		t.Errorf("%s refresh returned a forbidden Lock-Token response header", label)
		return strictClass2Failure, nil
	}
	actives, ok := strictClass2ResponseActives(t, label, response)
	if !ok {
		return strictClass2Failure, nil
	}
	var selected *strictClass2ActiveLock
	for index := range actives {
		if actives[index].token == token {
			selected = &actives[index]
			break
		}
	}
	if selected == nil {
		t.Errorf("%s refresh did not return the original lock token %q", label, token)
		return strictClass2Failure, nil
	}
	valid := strictClass2CheckActive(t, label, resource.path, *selected, details, true)
	if !strictClass2ResponseTimeout(t, label, response, *selected) {
		valid = false
	}
	if selected.timeout != "" {
		details.timeout, _ = strictClass2TimeoutValue(selected.timeout)
		state.details[token] = details
	}
	if !valid {
		return strictClass2Failure, nil
	}
	state.refreshes++
	return strictClass2Success, nil
}

func strictClass2SupportedScopes(node *strictXMLNode) map[string]bool {
	scopes := map[string]bool{}
	for _, entry := range strictXMLChildren(node, davNamespace, "lockentry") {
		if strictXMLFirst(strictXMLFirst(entry, davNamespace, "locktype"), davNamespace, "write") == nil {
			continue
		}
		lockscope := strictXMLFirst(entry, davNamespace, "lockscope")
		if strictXMLFirst(lockscope, davNamespace, "exclusive") != nil {
			scopes["exclusive"] = true
		}
		if strictXMLFirst(lockscope, davNamespace, "shared") != nil {
			scopes["shared"] = true
		}
	}
	return scopes
}

func strictClass2Readback(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource, label string) (map[string]strictClass2ActiveLock, map[string]bool, strictClass2Result, error) {
	t := state.base.t
	body := dav.PropfindBody(false, `<D:supportedlock/>`, `<D:lockdiscovery/>`)
	response, err := t.Fixtures.Request(ctx, "PROPFIND", resource.path, body, map[string]string{"Depth": "0"})
	if err != nil {
		return nil, nil, strictClass2Failure, err
	}
	strictNoteStatus(t, label, response)
	switch response.Status {
	case http.StatusForbidden, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		t.Notef("reduced coverage: %s property readback returned HTTP %d", label, response.Status)
		return nil, nil, strictClass2Reduced, nil
	}
	if response.Status != 207 {
		t.Errorf("%s PROPFIND returned HTTP %d, want 207", label, response.Status)
		return nil, nil, strictClass2Failure, nil
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s returned malformed multistatus XML: %v", label, err)
		return nil, nil, strictClass2Failure, nil
	}
	resourceResponse := strictXMLResponse(root, resource.path)
	if resourceResponse == nil {
		t.Errorf("%s multistatus omitted the exact resource response", label)
		return nil, nil, strictClass2Failure, nil
	}
	valid := true
	supportedNode := strictXMLProperty(resourceResponse, davNamespace, "supportedlock", 200)
	if supportedNode == nil {
		t.Errorf("%s omitted successful DAV:supportedlock", label)
		valid = false
	}
	discovery := strictXMLProperty(resourceResponse, davNamespace, "lockdiscovery", 200)
	if discovery == nil {
		t.Errorf("%s omitted successful DAV:lockdiscovery", label)
		valid = false
	}
	if !valid {
		return nil, nil, strictClass2Failure, nil
	}
	supported := strictClass2SupportedScopes(supportedNode)
	actives := map[string]strictClass2ActiveLock{}
	var ordered []strictClass2ActiveLock
	for _, node := range strictXMLChildren(discovery, davNamespace, "activelock") {
		active := strictClass2ParseActive(node)
		ordered = append(ordered, active)
		if active.token != "" {
			actives[active.token] = active
		}
	}
	expectedTokens := make([]string, 0, len(state.locks[resource.path]))
	for token := range state.locks[resource.path] {
		expectedTokens = append(expectedTokens, token)
	}
	sort.Strings(expectedTokens)
	if len(ordered) != len(expectedTokens) {
		t.Errorf("%s lockdiscovery has %d activelock elements, want %d", label, len(ordered), len(expectedTokens))
		for _, active := range ordered {
			strictClass2TrackToken(state, resource.path, active.token)
		}
		return nil, supported, strictClass2Failure, nil
	}
	for _, active := range ordered {
		if !active.write || active.depth != "0" {
			t.Errorf("%s lockdiscovery contains an invalid write/depth activelock", label)
			valid = false
		}
		if active.timeout != "" {
			if _, ok := strictClass2TimeoutValue(active.timeout); !ok {
				t.Errorf("%s lockdiscovery contains invalid timeout %q", label, active.timeout)
				valid = false
			}
		}
	}
	for _, token := range expectedTokens {
		active, ok := actives[token]
		if !ok {
			for _, candidate := range ordered {
				if candidate.token == "" {
					t.Notef("%s lockdiscovery omitted lock tokens; token-specific comparison is reduced", label)
					return nil, supported, strictClass2Reduced, nil
				}
			}
			t.Errorf("%s lockdiscovery omitted expected lock token %q", label, token)
			valid = false
			continue
		}
		details := state.details[token]
		if !strictClass2CheckActive(t, label, resource.path, active, details, true) {
			valid = false
		}
		if !supported[details.scope] {
			t.Errorf("%s DAV:supportedlock no longer advertises active %s scope", label, details.scope)
			valid = false
		}
	}
	if !valid {
		return nil, supported, strictClass2Failure, nil
	}
	return actives, supported, strictClass2Success, nil
}

func strictClass2Options(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource) (strictClass2Result, error) {
	t := state.base.t
	response, err := t.Fixtures.Options(ctx, resource.path)
	if err != nil {
		return strictClass2Failure, err
	}
	strictNoteStatus(t, "19b.17 OPTIONS "+resource.path, response)
	if response.Status < 200 || response.Status >= 300 {
		t.Notef("reduced coverage: OPTIONS %s returned HTTP %d", resource.path, response.Status)
		return strictClass2Reduced, nil
	}
	if !strictHeaderToken(response.Headers, "DAV", "1") || !strictHeaderToken(response.Headers, "DAV", "2") {
		t.Notef("reduced coverage: OPTIONS %s DAV header %q does not advertise both Class 1 and Class 2", resource.path, response.Headers.Get("DAV"))
		return strictClass2Reduced, nil
	}
	if !strictHeaderToken(response.Headers, "Allow", "LOCK") {
		t.Notef("reduced coverage: OPTIONS %s Allow header omits LOCK", resource.path)
	}
	return strictClass2Success, nil
}

func strictClass2Conflict(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource, scope, label string) (strictClass2Result, error) {
	t := state.base.t
	owner := `<D:owner><D:href>urn:example:conflict</D:href></D:owner>`
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", resource.path, strictClass2LockBody(scope, owner), map[string]string{"Depth": "0", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return strictClass2Failure, err
	}
	strictNoteStatus(t, label, response)
	if response.Status == 200 {
		token := strictClass2HeaderToken(response.Headers.Get("Lock-Token"))
		strictClass2TrackToken(state, resource.path, token)
		t.Errorf("%s conflicting %s LOCK was accepted with HTTP 200", label, scope)
		return strictClass2Failure, nil
	}
	if response.Status != http.StatusLocked {
		t.Errorf("%s conflicting %s LOCK returned HTTP %d, want 423", label, scope, response.Status)
		return strictClass2Failure, nil
	}
	strictNotePrecondition(t, label, response.Body, davNamespace, "no-conflicting-lock")
	state.conflicts++
	return strictClass2Success, nil
}

func strictClass2Unlock(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource, token, label string) (strictClass2Result, error) {
	t := state.base.t
	response, err := t.Fixtures.RequestNoRedirect(ctx, "UNLOCK", resource.path, nil, map[string]string{"Lock-Token": "<" + token + ">"})
	if err != nil {
		return strictClass2Failure, err
	}
	strictNoteStatus(t, label, response)
	if response.Status != 204 {
		t.Errorf("%s UNLOCK returned HTTP %d, want 204", label, response.Status)
		return strictClass2Failure, nil
	}
	delete(state.locks[resource.path], token)
	return strictClass2Success, nil
}

func strictClass2RunExclusiveFile(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource) (int, strictClass2Result, error) {
	owner := `<D:owner><D:href>urn:example:owner-a</D:href></D:owner>`
	token, result, err := strictClass2Create(ctx, state, resource, "exclusive", owner, "Second-60", "19b.17 exclusive file creation")
	if err != nil || result != strictClass2Success {
		return 0, result, err
	}
	created := 1
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 exclusive file creation readback")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	for _, scope := range []string{"shared", "exclusive"} {
		result, err = strictClass2Conflict(ctx, state, resource, scope, "19b.17 "+scope+" over exclusive")
		if result != strictClass2Success || err != nil {
			return created, result, err
		}
		_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 conflict preservation readback")
		if result != strictClass2Success || err != nil {
			return created, result, err
		}
	}
	result, err = strictClass2Unlock(ctx, state, resource, token, "19b.17 exclusive file UNLOCK")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 exclusive file unlock readback")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	relocked, result, err := strictClass2Create(ctx, state, resource, "exclusive", "", "Infinite", "19b.17 exclusive file relock without owner")
	if err != nil || result != strictClass2Success {
		return created, result, err
	}
	created++
	result, err = strictClass2Refresh(ctx, state, resource, relocked, "Second-120", "19b.17 exclusive file refresh")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 exclusive file refresh readback")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	result, err = strictClass2Unlock(ctx, state, resource, relocked, "19b.17 exclusive file relock UNLOCK")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 exclusive file final readback")
	return created, result, err
}

func strictClass2RunCollection(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource) (int, strictClass2Result, error) {
	owner := `<D:owner xml:lang="en">Owner <D:contact kind="email">mailto:owner@example.com</D:contact></D:owner>`
	token, result, err := strictClass2Create(ctx, state, resource, "exclusive", owner, "Second-120", "19b.17 collection creation")
	if err != nil || result != strictClass2Success {
		return 0, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 collection creation readback")
	if result != strictClass2Success || err != nil {
		return 1, result, err
	}
	result, err = strictClass2Refresh(ctx, state, resource, token, "Infinite", "19b.17 collection refresh")
	if result != strictClass2Success || err != nil {
		return 1, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 collection refresh readback")
	if result != strictClass2Success || err != nil {
		return 1, result, err
	}
	result, err = strictClass2Unlock(ctx, state, resource, token, "19b.17 collection UNLOCK")
	if result != strictClass2Success || err != nil {
		return 1, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 collection final readback")
	return 1, result, err
}

func strictClass2TimeoutNotRestarted(before, after string) bool {
	if before == "Infinite" || after == "Infinite" {
		return before == after
	}
	beforeValue, beforeOK := strictClass2TimeoutValue(before)
	afterValue, afterOK := strictClass2TimeoutValue(after)
	if !beforeOK || !afterOK || beforeValue != before || afterValue != after {
		return false
	}
	beforeSeconds, _ := strconv.ParseUint(strings.TrimPrefix(before, "Second-"), 10, 32)
	afterSeconds, _ := strconv.ParseUint(strings.TrimPrefix(after, "Second-"), 10, 32)
	return afterSeconds <= beforeSeconds
}

func strictClass2RunShared(ctx context.Context, state *strictClass2LockState, resource *strictClass2Resource) (int, strictClass2Result, error) {
	ownerOne := `<D:owner><D:href>urn:example:shared-one</D:href></D:owner>`
	ownerTwo := `<D:owner><D:href>urn:example:shared-two</D:href></D:owner>`
	first, result, err := strictClass2Create(ctx, state, resource, "shared", ownerOne, "Second-180", "19b.17 first shared creation")
	if err != nil || result != strictClass2Success {
		return 0, result, err
	}
	second, result, err := strictClass2Create(ctx, state, resource, "shared", ownerTwo, "Second-240", "19b.17 second shared creation")
	if err != nil || result != strictClass2Success {
		return 1, result, err
	}
	created := 2
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 shared creation readback")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	otherBefore := state.details[second].timeout
	result, err = strictClass2Refresh(ctx, state, resource, first, "Second-300", "19b.17 shared refresh with sibling")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	actives, _, result, err := strictClass2Readback(ctx, state, resource, "19b.17 shared refresh readback")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	if other := actives[second]; otherBefore == "" || other.timeout == "" {
		state.base.t.Notef("19b.17 other shared lock timeout comparison is reduced because a timeout element was omitted")
	} else if !strictClass2TimeoutNotRestarted(otherBefore, other.timeout) {
		state.base.t.Errorf("19b.17 shared refresh restarted the other lock timeout from %q to %q", otherBefore, other.timeout)
		return created, strictClass2Failure, nil
	}
	result, err = strictClass2Conflict(ctx, state, resource, "exclusive", "19b.17 exclusive over shared")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 shared conflict readback")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	result, err = strictClass2Unlock(ctx, state, resource, first, "19b.17 first shared UNLOCK")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 remaining shared readback")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	result, err = strictClass2Unlock(ctx, state, resource, second, "19b.17 second shared UNLOCK")
	if result != strictClass2Success || err != nil {
		return created, result, err
	}
	_, _, result, err = strictClass2Readback(ctx, state, resource, "19b.17 shared final readback")
	return created, result, err
}

func strictClass2Cleanup(ctx context.Context, state *strictClass2LockState) error {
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
			if response.Status != 204 {
				errs = append(errs, fmt.Errorf("cleanup UNLOCK %s returned HTTP %d", path, response.Status))
				continue
			}
			delete(state.locks[path], token)
		}
	}
	return errors.Join(errors.Join(errs...), strictAlreadyCleanup(ctx, state.base))
}

func runStrictClass2Lock(ctx context.Context, t *harness.T) (runErr error) {
	base := &strictAlreadyRunState{t: t, root: davCol(t, "col-19b-17")}
	base.sentinel = base.root + "/sentinel.txt"
	state := &strictClass2LockState{
		base: base, locks: map[string]map[string]bool{}, details: map[string]strictClass2LockDetails{},
		tokens: map[string]bool{}, supported: map[string]map[string]bool{},
	}
	defer func() {
		runErr = errors.Join(runErr, strictClass2Cleanup(ctx, state))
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
	resources := []*strictClass2Resource{
		{name: "exclusive-file", path: base.root + "/exclusive.txt", available: true},
		{name: "collection", path: base.root + "/collection", collection: true, available: true},
		{name: "shared-file", path: base.root + "/shared.txt", available: true},
	}
	for _, resource := range resources {
		preflight, err := t.Fixtures.GET(ctx, resource.path)
		if err != nil {
			return err
		}
		if preflight.Status != 404 {
			return fmt.Errorf("fixtures: Class 2 resource %s preflight returned HTTP %d", resource.path, preflight.Status)
		}
		base.generated = append(base.generated, resource.path)
		t.Fixtures.Track(resource.path)
		if resource.collection {
			response, err := t.Fixtures.Request(ctx, "MKCOL", resource.path, nil, nil)
			if err != nil {
				return err
			}
			if response.Status != 201 {
				switch response.Status {
				case 403, 405, 501:
					return fmt.Errorf("fixtures: MKCOL %s returned HTTP %d: %w", resource.path, response.Status, fixtures.ErrUnsupported)
				default:
					return fmt.Errorf("fixtures: MKCOL %s returned HTTP %d", resource.path, response.Status)
				}
			}
		} else {
			response, err := t.Fixtures.Request(ctx, "PUT", resource.path, []byte("class2-"+resource.name), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
			if err != nil {
				return err
			}
			switch response.Status {
			case 200, 201, 204:
			case 400, 403, 405, 409, 413, 415:
				return fmt.Errorf("fixtures: PUT %s returned HTTP %d: %w", resource.path, response.Status, fixtures.ErrUnsupported)
			default:
				return fmt.Errorf("fixtures: PUT %s returned HTTP %d", resource.path, response.Status)
			}
		}
	}
	for _, resource := range resources {
		result, err := strictClass2Options(ctx, state, resource)
		if err != nil {
			return err
		}
		if result == strictClass2Failure {
			return nil
		}
		if result == strictClass2Reduced {
			resource.available = false
			continue
		}
		_, supported, result, err := strictClass2Readback(ctx, state, resource, "19b.17 baseline properties "+resource.name)
		if err != nil {
			return err
		}
		state.supported[resource.path] = supported
		if result == strictClass2Failure {
			return nil
		}
		if result == strictClass2Reduced {
			resource.available = false
		}
	}
	executed := 0
	for _, scenario := range []struct {
		resource *strictClass2Resource
		run      func(context.Context, *strictClass2LockState, *strictClass2Resource) (int, strictClass2Result, error)
	}{
		{resources[0], strictClass2RunExclusiveFile},
		{resources[1], strictClass2RunCollection},
		{resources[2], strictClass2RunShared},
	} {
		if !scenario.resource.available {
			continue
		}
		created, result, err := scenario.run(ctx, state, scenario.resource)
		executed += created
		if err != nil {
			return err
		}
		if result == strictClass2Failure {
			return nil
		}
		if result == strictClass2Reduced {
			if executed == 0 {
				return fmt.Errorf("no Class 2 lock profile could be exercised: %w", fixtures.ErrUnsupported)
			}
			t.Notef("reduced coverage: remaining Class 2 profiles were not exercised after %d successful lock creations", executed)
			return nil
		}
	}
	if executed == 0 {
		return fmt.Errorf("no Class 2 resource advertised a usable lock profile: %w", fixtures.ErrUnsupported)
	}
	t.Notef("completed Class 2 matrix with %d lock creations, %d refreshes, and %d conflict rejections", state.creations, state.refreshes, state.conflicts)
	return nil
}
