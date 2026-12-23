package groups

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/harness"
)

type strictRedirectFailureContent struct {
	path string
	body string
}

type strictRedirectFailureFixture struct {
	parent   string
	targetA  string
	targetB  string
	ordinary string
}

type strictRedirectFailureProfile struct {
	name         string
	precondition string
	withRef      bool
}

func (f *strictRedirectFailureFixture) reference() string {
	return f.parent + "/ref"
}

func (f *strictRedirectFailureFixture) contents() []strictRedirectFailureContent {
	return []strictRedirectFailureContent{{f.targetA, "target-a\n"}, {f.targetB, "target-b\n"}, {f.ordinary, "ordinary\n"}}
}

func strictRedirectFailureCache(t *harness.T, label string, response *client.Response) bool {
	if strictHeaderToken(response.Headers, "Cache-Control", "no-cache") || strictHeaderToken(response.Headers, "Cache-Control", "no-store") {
		return true
	}
	t.Errorf("%s Cache-Control = %q, want no-cache or no-store", label, response.Headers.Get("Cache-Control"))
	return false
}

func strictRedirectFailurePrecondition(body []byte, precondition string) (bool, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return false, nil
	}
	root, err := strictParseXML(body)
	if err != nil {
		return false, err
	}
	if root.Name.Space != davNamespace || root.Name.Local != "error" {
		return false, nil
	}
	return strictXMLFirst(root, davNamespace, precondition) != nil, nil
}

func strictRedirectFailureResponse(t *harness.T, label string, response *client.Response, precondition string) bool {
	strictNoteStatus(t, label, response)
	valid := strictRedirectFailureCache(t, label, response)
	if response.Status < 400 || response.Status >= 500 {
		t.Errorf("%s returned HTTP %d, want appropriate 4xx", label, response.Status)
		valid = false
	}
	if precondition != "" && response.Status >= 400 && response.Status < 500 {
		found, err := strictRedirectFailurePrecondition(response.Body, precondition)
		if err != nil {
			t.Errorf("%s returned malformed error XML: %v", label, err)
			valid = false
		} else if !found {
			t.Errorf("%s omitted DAV:error/DAV:%s", label, precondition)
			valid = false
		}
	}
	return valid
}

func strictRedirectFailureRequest(ctx context.Context, t *harness.T, method, path string, body []byte, ifHeader string) (*client.Response, error) {
	headers := map[string]string{"Apply-To-Redirect-Ref": "T", "Content-Type": "application/xml; charset=utf-8"}
	if ifHeader != "" {
		headers["If"] = ifHeader
	}
	return t.Fixtures.RequestNoRedirect(ctx, method, path, body, headers)
}

func strictRedirectFailureValidateCreated(ctx context.Context, t *harness.T, reference, target, lifetime, label string, response *client.Response) error {
	strictNoteStatus(t, label+" MKREDIRECTREF", response)
	valid := strictRedirectFailureCache(t, label+" MKREDIRECTREF", response)
	if response.Status != http.StatusCreated {
		t.Errorf("%s MKREDIRECTREF returned HTTP %d, want 201", label, response.Status)
		valid = false
	}
	if !strictRedirectSuccessBody(t, label+" MKREDIRECTREF", response, "mkredirectref-response") {
		valid = false
	}
	state, err := strictRedirectReadState(ctx, t, reference, label+" created")
	if err != nil {
		return err
	}
	if err := strictRedirectExpectState(t, label+" created", state, target, lifetime); err != nil {
		valid = false
	}
	if err := strictRedirectAllprop(ctx, t, reference, label+" created"); err != nil {
		return err
	}
	if !valid {
		return fmt.Errorf("%s creation response or state is invalid", label)
	}
	return nil
}

func strictRedirectFailureCreateRequired(ctx context.Context, t *harness.T, reference, target, lifetime, label string) error {
	t.Fixtures.Track(reference)
	response, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", reference, strictRedirectCreateBody(target, lifetime), "")
	if err != nil {
		return err
	}
	return strictRedirectFailureValidateCreated(ctx, t, reference, target, lifetime, label, response)
}

func strictRedirectFailureValidateUpdated(ctx context.Context, t *harness.T, reference, target, lifetime, label string, response *client.Response) error {
	strictNoteStatus(t, label+" UPDATEREDIRECTREF", response)
	valid := strictRedirectFailureCache(t, label+" UPDATEREDIRECTREF", response)
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s UPDATEREDIRECTREF returned HTTP %d, want 2xx", label, response.Status)
		valid = false
	}
	if !strictRedirectSuccessBody(t, label+" UPDATEREDIRECTREF", response, "updateredirectref-response") {
		valid = false
	}
	state, err := strictRedirectReadState(ctx, t, reference, label+" updated")
	if err != nil {
		return err
	}
	if err := strictRedirectExpectState(t, label+" updated", state, target, lifetime); err != nil {
		valid = false
	}
	if !valid {
		return fmt.Errorf("%s update response or state is invalid", label)
	}
	return nil
}

func strictRedirectFailureMembers(ctx context.Context, t *harness.T, parent, label string) ([]string, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", parent, propfindProps("<D:resourcetype/>"), map[string]string{"Depth": "1", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" members", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s members returned HTTP %d, want 207", label, response.Status)
		return nil, fmt.Errorf("%s members returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s members returned malformed XML: %v", label, err)
		return nil, fmt.Errorf("%s members returned malformed XML", label)
	}
	var members []string
	parentResponses := 0
	valid := true
	parentPath := strictHrefPath("/" + strings.TrimPrefix(parent, "/"))
	for _, resource := range strictXMLChildren(root, davNamespace, "response") {
		href := strictXMLText(strictXMLFirst(resource, davNamespace, "href"))
		if href == "" {
			t.Errorf("%s members returned an empty href", label)
			return nil, fmt.Errorf("%s members returned an empty href", label)
		}
		resourcePath := strictHrefPath(href)
		if resourcePath == parentPath {
			parentResponses++
			continue
		}
		remainder := strings.TrimPrefix(resourcePath, parentPath+"/")
		if remainder == resourcePath || remainder == "" || strings.Contains(remainder, "/") {
			t.Errorf("%s members returned non-member href %s", label, href)
			valid = false
			continue
		}
		members = append(members, href)
	}
	if parentResponses != 1 {
		t.Errorf("%s members returned %d collection responses, want exactly one", label, parentResponses)
		valid = false
	}
	if !valid {
		return nil, fmt.Errorf("%s member response is invalid", label)
	}
	return members, nil
}

func strictRedirectFailureExpectMissing(ctx context.Context, t *harness.T, path, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", path, propfindProps("<D:resourcetype/>"), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" absent", response)
	if response.Status != http.StatusNotFound && response.Status != http.StatusConflict {
		t.Errorf("%s returned HTTP %d, want 404 or 409 for an absent resource", label, response.Status)
		return fmt.Errorf("%s returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictRedirectFailureExpectState(ctx context.Context, t *harness.T, label, parent string, before []string, fixture *strictRedirectFailureFixture, reference, target, lifetime string, missing []string) error {
	after, err := strictRedirectFailureMembers(ctx, t, parent, label)
	if err != nil {
		return err
	}
	valid := true
	if !strictHrefSetEqual(after, before) {
		t.Errorf("%s members changed from %v to %v", label, before, after)
		valid = false
	}
	if reference != "" {
		state, err := strictRedirectReadState(ctx, t, reference, label+" reference")
		if err != nil {
			return err
		}
		if err := strictRedirectExpectState(t, label+" reference", state, target, lifetime); err != nil {
			valid = false
		}
		get, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
		if err != nil {
			return err
		}
		if !strictRedirectExpectResponseTargets(t, label+" reference redirect", get, strictRedirectLifetimeStatus(lifetime), reference, reference, target, target) {
			valid = false
		}
	}
	for _, content := range fixture.contents() {
		if err := strictRedirectExpectContent(ctx, t, content.path, content.body, label+" content"); err != nil {
			valid = false
		}
	}
	for _, path := range missing {
		if err := strictRedirectFailureExpectMissing(ctx, t, path, label+" rollback"); err != nil {
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("%s rollback differs", label)
	}
	return nil
}

func strictRedirectFailureNewFixture(ctx context.Context, t *harness.T, name string, withReference bool) (*strictRedirectFailureFixture, error) {
	label := "19g.8 fixture " + name
	parent := davCol(t, "strict-redirect-failure-"+name)
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return nil, err
	}
	fixture := &strictRedirectFailureFixture{parent: parent, targetA: parent + "/a.txt", targetB: parent + "/b.txt", ordinary: parent + "/ordinary.txt"}
	for _, item := range []struct {
		path string
		body string
	}{{fixture.targetA, "target-a\n"}, {fixture.targetB, "target-b\n"}, {fixture.ordinary, "ordinary\n"}} {
		if err := strictRedirectPut(ctx, t, item.path, item.body); err != nil {
			return nil, err
		}
	}
	if withReference {
		if err := strictRedirectFailureCreateRequired(ctx, t, fixture.reference(), "a.txt", "temporary", label+" reference"); err != nil {
			return nil, err
		}
	}
	return fixture, nil
}

func strictRedirectFailureUnknownBody(method, target string) []byte {
	root := "mkredirectref"
	if method == "UPDATEREDIRECTREF" {
		root = "updateredirectref"
	}
	return []byte(`<?xml version="1.0"?><D:` + root + ` xmlns:D="DAV:"><D:reftarget><D:href>` + strictOrderXMLEscape(target) + `</D:href></D:reftarget><D:redirect-lifetime><D:unknown/></D:redirect-lifetime></D:` + root + `>`)
}

func strictRedirectCreateFailureProfile(ctx context.Context, t *harness.T, profile strictRedirectFailureProfile) (bool, error) {
	label := "19g.8 MKREDIRECTREF " + profile.name
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "create-"+profile.name, profile.withRef)
	if err != nil {
		return false, err
	}
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before")
	if err != nil {
		return false, err
	}
	requestPath := fixture.parent + "/" + profile.name
	body := strictRedirectCreateBody("b.txt", "temporary")
	reference := ""
	var missing []string
	switch profile.name {
	case "existing-reference":
		requestPath = fixture.reference()
		reference = requestPath
	case "missing-parent":
		missingParent := fixture.parent + "/missing"
		t.Fixtures.Track(missingParent)
		requestPath = missingParent + "/child"
		t.Fixtures.Track(requestPath)
		missing = []string{requestPath, missingParent}
	case "noncollection-parent":
		requestPath = fixture.targetA + "/child"
		t.Fixtures.Track(requestPath)
		missing = []string{requestPath}
	case "illegal-reftarget":
		body = strictRedirectCreateBody("http://[::1", "temporary")
		t.Fixtures.Track(requestPath)
		missing = []string{requestPath}
	case "malformed-body":
		body = []byte(`<?xml version="1.0"?><D:mkredirectref xmlns:D="DAV:"><D:reftarget>`)
		t.Fixtures.Track(requestPath)
		missing = []string{requestPath}
	default:
		t.Fixtures.Track(requestPath)
		missing = []string{requestPath}
	}
	response, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", requestPath, body, "")
	if err != nil {
		return false, err
	}
	valid := strictRedirectFailureResponse(t, label, response, profile.precondition)
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" after", fixture.parent, before, fixture, reference, "a.txt", "temporary", missing)
	if !valid {
		return false, fmt.Errorf("%s rejection is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	return true, nil
}

func strictRedirectUpdateFailureProfile(ctx context.Context, t *harness.T, profile strictRedirectFailureProfile) (bool, error) {
	label := "19g.8 UPDATEREDIRECTREF " + profile.name
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "update-"+profile.name, profile.withRef)
	if err != nil {
		return false, err
	}
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before")
	if err != nil {
		return false, err
	}
	requestPath := fixture.reference()
	reference := requestPath
	body := strictRedirectUpdateBody("b.txt", "")
	switch profile.name {
	case "nonreference":
		requestPath = fixture.ordinary
		reference = ""
	case "illegal-reftarget":
		body = strictRedirectUpdateBody("http://[::1", "")
	case "malformed-body":
		body = []byte(`<?xml version="1.0"?><D:updateredirectref xmlns:D="DAV:"><D:reftarget>`)
	case "unknown-lifetime":
		body = strictRedirectFailureUnknownBody("UPDATEREDIRECTREF", "b.txt")
	}
	response, err := strictRedirectFailureRequest(ctx, t, "UPDATEREDIRECTREF", requestPath, body, "")
	if err != nil {
		return false, err
	}
	valid := strictRedirectFailureResponse(t, label, response, profile.precondition)
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" after", fixture.parent, before, fixture, reference, "a.txt", "temporary", nil)
	if !valid {
		return false, fmt.Errorf("%s rejection is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	return true, nil
}

func strictRedirectFailureLock(ctx context.Context, t *harness.T, path, label string) (string, bool, error) {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "LOCK", path, dav.LockBody("caldavtest", 120), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T", "Timeout": "Second-120", "Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return "", false, err
	}
	strictNoteStatus(t, label+" LOCK", response)
	if response.Status >= 400 && response.Status < 500 || response.Status == http.StatusNotImplemented {
		t.Notef("%s LOCK profile skipped: LOCK returned HTTP %d", label, response.Status)
		return "", false, nil
	}
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s LOCK returned HTTP %d, want 2xx or an optional refusal", label, response.Status)
		return "", false, fmt.Errorf("%s LOCK returned HTTP %d", label, response.Status)
	}
	token := strings.Trim(strings.TrimSpace(response.Headers.Get("Lock-Token")), "<>")
	if token == "" {
		token = dav.LockToken(response.Body)
	}
	if token == "" {
		t.Errorf("%s LOCK omitted a lock token", label)
		return "", false, fmt.Errorf("%s LOCK omitted a token", label)
	}
	return token, true, nil
}

func strictRedirectCreatePermanentProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.8 MKREDIRECTREF permanent-lifetime"
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "create-permanent", false)
	if err != nil {
		return false, err
	}
	candidate := fixture.parent + "/permanent"
	t.Fixtures.Track(candidate)
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before")
	if err != nil {
		return false, err
	}
	response, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", candidate, strictRedirectCreateBody("b.txt", "permanent"), "")
	if err != nil {
		return false, err
	}
	if response.Status >= 200 && response.Status < 300 {
		if err := strictRedirectFailureValidateCreated(ctx, t, candidate, "b.txt", "permanent", label+" accepted", response); err != nil {
			return false, err
		}
		t.Notef("%s optional permanent lifetime accepted", label)
		return true, nil
	}
	valid := strictRedirectFailureResponse(t, label, response, "redirect-lifetime-supported")
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" refused", fixture.parent, before, fixture, "", "", "", []string{candidate})
	if !valid {
		return false, fmt.Errorf("%s refusal is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	t.Notef("%s optional permanent lifetime refused with DAV:redirect-lifetime-supported", label)
	return true, nil
}

func strictRedirectCreateUnknownLifetimeProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.8 MKREDIRECTREF unknown-lifetime"
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "create-unknown-lifetime", false)
	if err != nil {
		return false, err
	}
	candidate := fixture.parent + "/unknown"
	t.Fixtures.Track(candidate)
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before")
	if err != nil {
		return false, err
	}
	response, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", candidate, strictRedirectFailureUnknownBody("MKREDIRECTREF", "b.txt"), "")
	if err != nil {
		return false, err
	}
	valid := strictRedirectFailureResponse(t, label, response, "redirect-lifetime-supported")
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" after", fixture.parent, before, fixture, "", "", "", []string{candidate})
	if !valid {
		return false, fmt.Errorf("%s rejection is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	return true, nil
}

func strictRedirectCreateNameProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.8 MKREDIRECTREF name-allowed"
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "create-name", false)
	if err != nil {
		return false, err
	}
	candidate := fixture.parent + "/" + strings.Repeat("n", 256)
	t.Fixtures.Track(candidate)
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before")
	if err != nil {
		return false, err
	}
	response, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", candidate, strictRedirectCreateBody("b.txt", "temporary"), "")
	if err != nil {
		return false, err
	}
	if response.Status >= 200 && response.Status < 300 {
		if err := strictRedirectFailureValidateCreated(ctx, t, candidate, "b.txt", "temporary", label+" accepted", response); err != nil {
			return false, err
		}
		t.Notef("%s name-allowed profile skipped: server accepted the candidate name", label)
		return false, nil
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented || response.Status == http.StatusRequestURITooLong {
		strictNoteStatus(t, label, response)
		t.Notef("%s name-allowed profile skipped: server returned HTTP %d", label, response.Status)
		return false, nil
	}
	valid := strictRedirectFailureResponse(t, label, response, "name-allowed")
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" after", fixture.parent, before, fixture, "", "", "", []string{candidate})
	if !valid {
		return false, fmt.Errorf("%s rejection is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	return true, nil
}

func strictRedirectCreateLockedProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.8 MKREDIRECTREF locked-parent"
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "create-locked", false)
	if err != nil {
		return false, err
	}
	token, supported, err := strictRedirectFailureLock(ctx, t, fixture.parent, label)
	if err != nil || !supported {
		return false, err
	}
	candidate := fixture.parent + "/locked-child"
	t.Fixtures.Track(candidate)
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before")
	if err != nil {
		return false, err
	}
	body := strictRedirectCreateBody("b.txt", "temporary")
	response, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", candidate, body, "")
	if err != nil {
		return false, err
	}
	valid := strictRedirectFailureResponse(t, label+" without token", response, "locked-update-allowed")
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" after", fixture.parent, before, fixture, "", "", "", []string{candidate})
	if !valid {
		return false, fmt.Errorf("%s rejection is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	control, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", candidate, body, strictSyncIfHeader(fixture.parent, token))
	if err != nil {
		return false, err
	}
	if err := strictRedirectFailureValidateCreated(ctx, t, candidate, "b.txt", "temporary", label+" token control", control); err != nil {
		return false, err
	}
	return true, nil
}

func strictRedirectCreateFailuresRun(ctx context.Context, t *harness.T) error {
	if _, err := strictRedirectFailureNewFixture(ctx, t, "create-control", true); err != nil {
		return err
	}
	count := 0
	for _, profile := range []strictRedirectFailureProfile{
		{name: "existing-reference", precondition: "resource-must-be-null", withRef: true},
		{name: "missing-parent", precondition: "parent-resource-must-be-non-null"},
		{name: "noncollection-parent", precondition: "parent-resource-must-be-non-null"},
		{name: "illegal-reftarget", precondition: "legal-reftarget"},
		{name: "malformed-body"},
	} {
		counted, err := strictRedirectCreateFailureProfile(ctx, t, profile)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	for _, run := range []func(context.Context, *harness.T) (bool, error){strictRedirectCreatePermanentProfile, strictRedirectCreateUnknownLifetimeProfile, strictRedirectCreateNameProfile, strictRedirectCreateLockedProfile} {
		counted, err := run(ctx, t)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.8 MKREDIRECTREF failures", count)
}

func strictRedirectUpdateAdvertised(ctx context.Context, t *harness.T, reference, label string) (bool, error) {
	options, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", reference, nil, map[string]string{"Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" OPTIONS", options)
	if options.Status < 200 || options.Status >= 300 {
		t.Errorf("%s OPTIONS returned HTTP %d, want 2xx", label, options.Status)
		return false, fmt.Errorf("%s OPTIONS returned HTTP %d", label, options.Status)
	}
	if strictAllowMethods(options.Headers.Values("Allow"))["UPDATEREDIRECTREF"] {
		return true, nil
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", reference, propfindProps("<D:supported-method-set/>"), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" supported-method-set", response)
	if response.Status >= 400 && response.Status < 500 {
		return false, nil
	}
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s supported-method-set returned HTTP %d, want 207", label, response.Status)
		return false, fmt.Errorf("%s supported-method-set returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s supported-method-set returned malformed XML: %v", label, err)
		return false, fmt.Errorf("%s supported-method-set returned malformed XML", label)
	}
	resource := strictXMLResponse(root, reference)
	if resource == nil {
		t.Errorf("%s supported-method-set omitted %s", label, reference)
		return false, fmt.Errorf("%s supported-method-set response is missing", label)
	}
	methods := strictXMLProperty(resource, davNamespace, "supported-method-set", 200)
	return methods != nil && strictCapabilityMethodCount(methods, "UPDATEREDIRECTREF") > 0, nil
}

func strictRedirectUpdateControl(ctx context.Context, t *harness.T) error {
	label := "19g.8 UPDATEREDIRECTREF valid-control"
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "update-control", true)
	if err != nil {
		return err
	}
	reference := fixture.reference()
	advertised, err := strictRedirectUpdateAdvertised(ctx, t, reference, label)
	if err != nil {
		return err
	}
	if !advertised {
		return harness.NotApplicablef("%s UPDATEREDIRECTREF is not advertised on the fixture reference", label)
	}
	response, err := strictRedirectFailureRequest(ctx, t, "UPDATEREDIRECTREF", reference, strictRedirectUpdateBody("b.txt", ""), "")
	if err != nil {
		return err
	}
	if err := strictRedirectFailureValidateUpdated(ctx, t, reference, "b.txt", "temporary", label, response); err != nil {
		return err
	}
	get, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
	if err != nil {
		return err
	}
	if !strictRedirectExpectResponseTargets(t, label+" updated GET", get, http.StatusFound, reference, reference, "b.txt", "a.txt") {
		return fmt.Errorf("%s updated GET differs", label)
	}
	return nil
}

func strictRedirectUpdatePermanentProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.8 UPDATEREDIRECTREF permanent-lifetime"
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "update-permanent", true)
	if err != nil {
		return false, err
	}
	probe := fixture.parent + "/permanent-probe"
	t.Fixtures.Track(probe)
	beforeProbe, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before probe")
	if err != nil {
		return false, err
	}
	probeResponse, err := strictRedirectFailureRequest(ctx, t, "MKREDIRECTREF", probe, strictRedirectCreateBody("b.txt", "permanent"), "")
	if err != nil {
		return false, err
	}
	probeAccepted := probeResponse.Status >= 200 && probeResponse.Status < 300
	expectedPrecondition := "redirect-lifetime-update-supported"
	var probeMissing []string
	if probeAccepted {
		if err := strictRedirectFailureValidateCreated(ctx, t, probe, "b.txt", "permanent", label+" creation control", probeResponse); err != nil {
			return false, err
		}
	} else {
		expectedPrecondition = "redirect-lifetime-supported"
		probeMissing = []string{probe}
		valid := strictRedirectFailureResponse(t, label+" creation control", probeResponse, "redirect-lifetime-supported")
		stateErr := strictRedirectFailureExpectState(ctx, t, label+" creation rollback", fixture.parent, beforeProbe, fixture, "", "", "", probeMissing)
		if !valid {
			return false, fmt.Errorf("%s creation refusal is invalid", label)
		}
		if stateErr != nil {
			return false, stateErr
		}
	}
	reference := fixture.reference()
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before update")
	if err != nil {
		return false, err
	}
	response, err := strictRedirectFailureRequest(ctx, t, "UPDATEREDIRECTREF", reference, strictRedirectUpdateBody("b.txt", "permanent"), "")
	if err != nil {
		return false, err
	}
	if response.Status >= 200 && response.Status < 300 {
		if err := strictRedirectFailureValidateUpdated(ctx, t, reference, "b.txt", "permanent", label+" accepted", response); err != nil {
			return false, err
		}
		if !probeAccepted {
			t.Errorf("%s accepted a permanent update after refusing permanent creation", label)
			return false, fmt.Errorf("%s lifetime support is inconsistent", label)
		}
		get, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
		if err != nil {
			return false, err
		}
		if !strictRedirectExpectResponseTargets(t, label+" permanent GET", get, http.StatusMovedPermanently, reference, reference, "b.txt", "a.txt") {
			return false, fmt.Errorf("%s permanent GET differs", label)
		}
		t.Notef("%s optional permanent lifetime update accepted", label)
		return true, nil
	}
	valid := strictRedirectFailureResponse(t, label, response, expectedPrecondition)
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" after", fixture.parent, before, fixture, reference, "a.txt", "temporary", probeMissing)
	if probeAccepted {
		state, readErr := strictRedirectReadState(ctx, t, probe, label+" creation control")
		if readErr != nil {
			return false, readErr
		}
		if err := strictRedirectExpectState(t, label+" creation control", state, "b.txt", "permanent"); err != nil && stateErr == nil {
			stateErr = err
		}
	}
	if !valid {
		return false, fmt.Errorf("%s refusal is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	t.Notef("%s optional permanent lifetime update refused with DAV:%s", label, expectedPrecondition)
	return true, nil
}

func strictRedirectUpdateLockedProfile(ctx context.Context, t *harness.T) (bool, error) {
	label := "19g.8 UPDATEREDIRECTREF locked-reference"
	fixture, err := strictRedirectFailureNewFixture(ctx, t, "update-locked", true)
	if err != nil {
		return false, err
	}
	reference := fixture.reference()
	token, supported, err := strictRedirectFailureLock(ctx, t, reference, label)
	if err != nil || !supported {
		return false, err
	}
	before, err := strictRedirectFailureMembers(ctx, t, fixture.parent, label+" before")
	if err != nil {
		return false, err
	}
	body := strictRedirectUpdateBody("b.txt", "")
	response, err := strictRedirectFailureRequest(ctx, t, "UPDATEREDIRECTREF", reference, body, "")
	if err != nil {
		return false, err
	}
	valid := strictRedirectFailureResponse(t, label+" without token", response, "locked-update-allowed")
	stateErr := strictRedirectFailureExpectState(ctx, t, label+" after", fixture.parent, before, fixture, reference, "a.txt", "temporary", nil)
	if !valid {
		return false, fmt.Errorf("%s rejection is invalid", label)
	}
	if stateErr != nil {
		return false, stateErr
	}
	control, err := strictRedirectFailureRequest(ctx, t, "UPDATEREDIRECTREF", reference, body, strictSyncIfHeader(reference, token))
	if err != nil {
		return false, err
	}
	if err := strictRedirectFailureValidateUpdated(ctx, t, reference, "b.txt", "temporary", label+" token control", control); err != nil {
		return false, err
	}
	return true, nil
}

func strictRedirectUpdateFailuresRun(ctx context.Context, t *harness.T) error {
	if err := strictRedirectUpdateControl(ctx, t); err != nil {
		return err
	}
	count := 0
	for _, profile := range []strictRedirectFailureProfile{
		{name: "nonreference", precondition: "must-be-redirectref"},
		{name: "illegal-reftarget", precondition: "legal-reftarget", withRef: true},
		{name: "malformed-body", withRef: true},
		{name: "unknown-lifetime", precondition: "redirect-lifetime-supported", withRef: true},
	} {
		counted, err := strictRedirectUpdateFailureProfile(ctx, t, profile)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	for _, run := range []func(context.Context, *harness.T) (bool, error){strictRedirectUpdatePermanentProfile, strictRedirectUpdateLockedProfile} {
		counted, err := run(ctx, t)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.8 UPDATEREDIRECTREF failures", count)
}
