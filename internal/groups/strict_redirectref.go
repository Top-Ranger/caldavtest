package groups

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"caldavtest/internal/client"
	"caldavtest/internal/dav"
	"caldavtest/internal/fixtures"
	"caldavtest/internal/harness"
)

type strictRedirectState struct {
	target   string
	lifetime string
}

type strictRedirectLifetimeProfile struct {
	name     string
	lifetime string
	optional bool
}

func strictRedirectURL(t *harness.T, path string) *url.URL {
	parsed, _ := url.Parse(strings.TrimSuffix(t.Client.Root(), "/") + "/" + strings.TrimPrefix(path, "/"))
	return parsed
}

func strictRedirectSameURL(a, b *url.URL) bool {
	return strings.EqualFold(a.Scheme, b.Scheme) && strings.EqualFold(a.Host, b.Host) && a.EscapedPath() == b.EscapedPath() && a.RawQuery == b.RawQuery
}

func strictRedirectExpectedLocation(t *harness.T, requestPath, referencePath, reftarget string) (*url.URL, error) {
	referenceURL := strictRedirectURL(t, referencePath)
	target, err := referenceURL.Parse(reftarget)
	if err != nil {
		return nil, err
	}
	remainder := strings.TrimPrefix(requestPath, referencePath)
	if remainder != "" {
		if !strings.HasPrefix(remainder, "/") {
			return nil, fmt.Errorf("invalid redirect remainder %q", remainder)
		}
		target.Path = strings.TrimSuffix(target.Path, "/") + remainder
		target.RawPath = ""
	}
	return target, nil
}

func strictRedirectExpectResponse(t *harness.T, label string, response *client.Response, status int, requestPath, referencePath, reftarget string) bool {
	return strictRedirectExpectResponseTargets(t, label, response, status, requestPath, referencePath, reftarget, reftarget)
}

func strictRedirectExpectResponseTargets(t *harness.T, label string, response *client.Response, status int, requestPath, referencePath, reftarget, redirectRef string) bool {
	strictNoteStatus(t, label, response)
	valid := true
	if response.Status != status {
		t.Errorf("%s returned HTTP %d, want %d", label, response.Status, status)
		valid = false
	}
	if got := strings.TrimSpace(response.Headers.Get("Redirect-Ref")); got != redirectRef {
		t.Errorf("%s Redirect-Ref = %q, want %q", label, got, redirectRef)
		valid = false
	}
	location := strings.TrimSpace(response.Headers.Get("Location"))
	if location == "" {
		t.Errorf("%s omitted Location", label)
		return false
	}
	actual, err := strictRedirectURL(t, requestPath).Parse(location)
	if err != nil {
		t.Errorf("%s returned invalid Location %q: %v", label, location, err)
		return false
	}
	expected, err := strictRedirectExpectedLocation(t, requestPath, referencePath, reftarget)
	if err != nil {
		t.Errorf("%s could not resolve expected target: %v", label, err)
		return false
	}
	if !strictRedirectSameURL(actual, expected) {
		t.Errorf("%s Location resolves to %s, want %s", label, actual, expected)
		valid = false
	}
	return valid
}

func strictRedirectExpectNoCache(t *harness.T, label string, response *client.Response) {
	if !strictHeaderToken(response.Headers, "Cache-Control", "no-cache") && !strictHeaderToken(response.Headers, "Cache-Control", "no-store") {
		t.Errorf("%s Cache-Control = %q, want no-cache or no-store", label, response.Headers.Get("Cache-Control"))
	}
}

func strictRedirectSuccessBody(t *harness.T, label string, response *client.Response, rootName string) bool {
	body := bytes.TrimSpace(response.Body)
	if len(body) == 0 {
		return true
	}
	root, err := strictParseXML(body)
	if err != nil || root.Name.Space != davNamespace || root.Name.Local != rootName {
		t.Errorf("%s response root is not DAV:%s: %v", label, rootName, err)
		return false
	}
	return true
}

func strictRedirectReadState(ctx context.Context, t *harness.T, reference, label string) (strictRedirectState, error) {
	body := propfindProps("<D:resourcetype/>", "<D:reftarget/>", "<D:redirect-lifetime/>")
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", reference, body, map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return strictRedirectState{}, err
	}
	strictNoteStatus(t, label+" reference PROPFIND", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s reference PROPFIND returned HTTP %d, want 207 and no redirect", label, response.Status)
		return strictRedirectState{}, fmt.Errorf("%s reference PROPFIND returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s reference PROPFIND returned malformed XML: %v", label, err)
		return strictRedirectState{}, fmt.Errorf("%s reference PROPFIND returned malformed XML", label)
	}
	resource := strictXMLResponse(root, reference)
	if resource == nil {
		t.Errorf("%s reference PROPFIND omitted %s", label, reference)
		return strictRedirectState{}, fmt.Errorf("%s reference response is missing", label)
	}
	valid := true
	resourceType := strictXMLProperty(resource, davNamespace, "resourcetype", 200)
	if strictXMLFirst(resourceType, davNamespace, "redirectref") == nil {
		t.Errorf("%s resource lacks DAV:redirectref resourcetype", label)
		valid = false
	}
	reftarget := strictXMLProperty(resource, davNamespace, "reftarget", 200)
	href := strictXMLFirst(reftarget, davNamespace, "href")
	if href == nil {
		t.Errorf("%s omitted successful DAV:reftarget/DAV:href", label)
		valid = false
	}
	lifetimeNode := strictXMLProperty(resource, davNamespace, "redirect-lifetime", 200)
	lifetime := ""
	if strictXMLFirst(lifetimeNode, davNamespace, "temporary") != nil {
		lifetime = "temporary"
	}
	if strictXMLFirst(lifetimeNode, davNamespace, "permanent") != nil {
		if lifetime != "" {
			t.Errorf("%s returned both redirect lifetimes", label)
			valid = false
		}
		lifetime = "permanent"
	}
	if lifetime == "" {
		t.Errorf("%s omitted a valid DAV:redirect-lifetime", label)
		valid = false
	}
	state := strictRedirectState{lifetime: lifetime}
	if href != nil {
		state.target = strictXMLText(href)
	}
	if !valid {
		return state, fmt.Errorf("%s reference properties are invalid", label)
	}
	return state, nil
}

func strictRedirectExpectState(t *harness.T, label string, got strictRedirectState, target, lifetime string) error {
	if got.target != target || got.lifetime != lifetime {
		t.Errorf("%s state = target %q lifetime %q, want target %q lifetime %q", label, got.target, got.lifetime, target, lifetime)
		return fmt.Errorf("%s reference state differs", label)
	}
	return nil
}

func strictRedirectAllprop(ctx context.Context, t *harness.T, reference, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PROPFIND", reference, dav.PropfindBody(true), map[string]string{"Depth": "0", "Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" allprop", response)
	if response.Status != http.StatusMultiStatus {
		t.Errorf("%s allprop returned HTTP %d, want 207", label, response.Status)
		return fmt.Errorf("%s allprop returned HTTP %d", label, response.Status)
	}
	root, err := strictParseXML(response.Body)
	if err != nil {
		t.Errorf("%s allprop returned malformed XML: %v", label, err)
		return fmt.Errorf("%s allprop returned malformed XML", label)
	}
	resource := strictXMLResponse(root, reference)
	if resource == nil {
		t.Errorf("%s allprop omitted %s", label, reference)
		return fmt.Errorf("%s allprop omitted reference", label)
	}
	for _, property := range []string{"reftarget", "redirect-lifetime"} {
		if strictXMLProperty(resource, davNamespace, property, 200) != nil {
			t.Notef("SHOULD NOT: %s allprop returned DAV:%s", label, property)
		}
	}
	return nil
}

func strictRedirectExpectMissing(ctx context.Context, t *harness.T, reference, label string) error {
	response, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" missing reference GET", response)
	if response.Status != http.StatusNotFound {
		t.Errorf("%s reference GET returned HTTP %d, want 404", label, response.Status)
		return fmt.Errorf("%s reference returned HTTP %d", label, response.Status)
	}
	return nil
}

func strictRedirectMKCOL(ctx context.Context, t *harness.T, collection string) error {
	t.Fixtures.Track(collection)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKCOL", collection, nil, nil)
	if err != nil {
		return err
	}
	strictNoteStatus(t, "redirect fixture MKCOL "+collection, response)
	if response.Status == http.StatusCreated {
		return nil
	}
	if response.Status >= 400 && response.Status < 500 {
		return fmt.Errorf("redirect fixture MKCOL %s returned HTTP %d: %w", collection, response.Status, fixtures.ErrUnsupported)
	}
	t.Errorf("redirect fixture MKCOL %s returned HTTP %d, want 201", collection, response.Status)
	return fmt.Errorf("redirect fixture MKCOL returned HTTP %d", response.Status)
}

func strictRedirectPut(ctx context.Context, t *harness.T, path, body string) error {
	t.Fixtures.Track(path)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", path, []byte(body), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, "redirect fixture PUT "+path, response)
	if response.Status == http.StatusOK || response.Status == http.StatusCreated || response.Status == http.StatusNoContent {
		return nil
	}
	if response.Status >= 400 && response.Status < 500 {
		return fmt.Errorf("redirect fixture PUT %s returned HTTP %d: %w", path, response.Status, fixtures.ErrUnsupported)
	}
	t.Errorf("redirect fixture PUT %s returned HTTP %d", path, response.Status)
	return fmt.Errorf("redirect fixture PUT returned HTTP %d", response.Status)
}

func strictRedirectCreateBody(target, lifetime string) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><D:mkredirectref xmlns:D="DAV:"><D:reftarget><D:href>` + strictOrderXMLEscape(target) + `</D:href></D:reftarget>`)
	if lifetime != "" {
		body.WriteString(`<D:redirect-lifetime><D:` + lifetime + `/></D:redirect-lifetime>`)
	}
	body.WriteString(`</D:mkredirectref>`)
	return []byte(body.String())
}

func strictRedirectCreate(ctx context.Context, t *harness.T, reference, target, lifetime, label string, optional bool) (bool, error) {
	t.Fixtures.Track(reference)
	response, err := t.Fixtures.RequestNoRedirect(ctx, "MKREDIRECTREF", reference, strictRedirectCreateBody(target, lifetime), map[string]string{"Content-Type": "application/xml; charset=utf-8"})
	if err != nil {
		return false, err
	}
	strictNoteStatus(t, label+" MKREDIRECTREF", response)
	if response.Status != http.StatusCreated {
		if err := strictRedirectExpectMissing(ctx, t, reference, label+" failed creation"); err != nil {
			return false, err
		}
		if optional && response.Status >= 400 && response.Status < 500 {
			t.Notef("%s optional lifetime profile skipped: MKREDIRECTREF returned HTTP %d", label, response.Status)
			return false, nil
		}
		if response.Status >= 400 && response.Status < 500 {
			return false, fmt.Errorf("%s MKREDIRECTREF returned HTTP %d: %w", label, response.Status, fixtures.ErrUnsupported)
		}
		t.Errorf("%s MKREDIRECTREF returned HTTP %d, want 201", label, response.Status)
		return false, fmt.Errorf("%s MKREDIRECTREF returned HTTP %d", label, response.Status)
	}
	strictRedirectExpectNoCache(t, label+" MKREDIRECTREF", response)
	valid := strictRedirectSuccessBody(t, label+" MKREDIRECTREF", response, "mkredirectref-response")
	wantLifetime := lifetime
	if wantLifetime == "" {
		wantLifetime = "temporary"
	}
	state, err := strictRedirectReadState(ctx, t, reference, label+" created")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" created", state, target, wantLifetime); err != nil {
		valid = false
	}
	if err := strictRedirectAllprop(ctx, t, reference, label+" created"); err != nil {
		return false, err
	}
	if !valid {
		return false, fmt.Errorf("%s creation response or state is invalid", label)
	}
	return true, nil
}

func strictRedirectLifetimeStatus(lifetime string) int {
	if lifetime == "permanent" {
		return http.StatusMovedPermanently
	}
	return http.StatusFound
}

func strictRedirectRunLifetimeProfile(ctx context.Context, t *harness.T, profile strictRedirectLifetimeProfile) error {
	label := "19g.7 lifetime " + profile.name
	parent := davCol(t, "strict-redirect-lifetime-"+profile.name)
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return err
	}
	target := parent + "/target.txt"
	if err := strictRedirectPut(ctx, t, target, "redirect-target\n"); err != nil {
		return err
	}
	reference := parent + "/ref"
	created, err := strictRedirectCreate(ctx, t, reference, "target.txt", profile.lifetime, label, profile.optional)
	if err != nil || !created {
		return err
	}
	wantLifetime := profile.lifetime
	if wantLifetime == "" {
		wantLifetime = "temporary"
	}
	status := strictRedirectLifetimeStatus(wantLifetime)
	for _, probe := range []struct {
		method  string
		headers map[string]string
		body    []byte
	}{
		{method: "GET"},
		{method: "HEAD", headers: map[string]string{"Apply-To-Redirect-Ref": "F"}},
		{method: "PROPFIND", headers: map[string]string{"Depth": "0"}, body: propfindProps("<D:resourcetype/>")},
		{method: "OPTIONS"},
	} {
		response, err := t.Fixtures.RequestNoRedirect(ctx, probe.method, reference, probe.body, probe.headers)
		if err != nil {
			return err
		}
		if !strictRedirectExpectResponse(t, label+" default "+probe.method, response, status, reference, reference, "target.txt") {
			return fmt.Errorf("%s default %s response differs", label, probe.method)
		}
	}
	options, err := t.Fixtures.RequestNoRedirect(ctx, "OPTIONS", reference, nil, map[string]string{"Apply-To-Redirect-Ref": "T"})
	if err != nil {
		return err
	}
	strictNoteStatus(t, label+" Apply-T OPTIONS", options)
	if options.Status < 200 || options.Status >= 300 {
		t.Errorf("%s Apply-To-Redirect-Ref T OPTIONS returned HTTP %d, want non-3xx success", label, options.Status)
		return fmt.Errorf("%s Apply-T OPTIONS returned HTTP %d", label, options.Status)
	}
	if profile.name == "default" {
		ordinary, err := t.Fixtures.RequestNoRedirect(ctx, "GET", target, nil, map[string]string{"Apply-To-Redirect-Ref": "T"})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" ordinary Apply-T GET", ordinary)
		if ordinary.Status != http.StatusOK || string(ordinary.Body) != "redirect-target\n" {
			t.Errorf("%s Apply-To-Redirect-Ref was not ignored on an ordinary resource", label)
			return fmt.Errorf("%s ordinary Apply-T response differs", label)
		}
		updated, err := t.Fixtures.RequestNoRedirect(ctx, "PUT", target, []byte("updated-target\n"), map[string]string{"Content-Type": "text/plain; charset=utf-8"})
		if err != nil {
			return err
		}
		strictNoteStatus(t, label+" target PUT", updated)
		if updated.Status != http.StatusOK && updated.Status != http.StatusNoContent {
			t.Errorf("%s target PUT returned HTTP %d, want 200 or 204", label, updated.Status)
			return fmt.Errorf("%s target PUT returned HTTP %d", label, updated.Status)
		}
		state, err := strictRedirectReadState(ctx, t, reference, label+" target update")
		if err != nil {
			return err
		}
		if err := strictRedirectExpectState(t, label+" target update", state, "target.txt", wantLifetime); err != nil {
			return err
		}
		get, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
		if err != nil {
			return err
		}
		if !strictRedirectExpectResponse(t, label+" target update GET", get, status, reference, reference, "target.txt") {
			return fmt.Errorf("%s target update changed the reference response", label)
		}
		if err := strictRedirectExpectContent(ctx, t, target, "updated-target\n", label+" updated target"); err != nil {
			return err
		}
	}
	return nil
}

func strictRedirectLifetimesRun(ctx context.Context, t *harness.T) error {
	for _, profile := range []strictRedirectLifetimeProfile{{name: "default"}, {name: "temporary", lifetime: "temporary"}, {name: "permanent", lifetime: "permanent", optional: true}} {
		if err := strictRedirectRunLifetimeProfile(ctx, t, profile); err != nil {
			return err
		}
	}
	return nil
}

func strictRedirectUpdateBody(target, lifetime string) []byte {
	var body strings.Builder
	body.WriteString(`<?xml version="1.0"?><D:updateredirectref xmlns:D="DAV:">`)
	if target != "" {
		body.WriteString(`<D:reftarget><D:href>` + strictOrderXMLEscape(target) + `</D:href></D:reftarget>`)
	}
	if lifetime != "" {
		body.WriteString(`<D:redirect-lifetime><D:` + lifetime + `/></D:redirect-lifetime>`)
	}
	body.WriteString(`</D:updateredirectref>`)
	return []byte(body.String())
}

func strictRedirectSendUpdate(ctx context.Context, t *harness.T, reference string, body []byte, apply bool, label string) (*client.Response, error) {
	headers := map[string]string{"Content-Type": "application/xml; charset=utf-8"}
	if apply {
		headers["Apply-To-Redirect-Ref"] = "T"
	}
	response, err := t.Fixtures.RequestNoRedirect(ctx, "UPDATEREDIRECTREF", reference, body, headers)
	if err != nil {
		return nil, err
	}
	strictNoteStatus(t, label+" UPDATEREDIRECTREF", response)
	if response.Status != http.StatusMethodNotAllowed && response.Status != http.StatusNotImplemented {
		strictRedirectExpectNoCache(t, label+" UPDATEREDIRECTREF", response)
	}
	if apply && response.Status >= 200 && response.Status < 300 {
		strictRedirectSuccessBody(t, label+" UPDATEREDIRECTREF", response, "updateredirectref-response")
	}
	return response, nil
}

func strictRedirectSetupUpdate(ctx context.Context, t *harness.T, name string) (string, string, string, error) {
	label := "19g.7 update " + name
	parent := davCol(t, "strict-redirect-update-"+name)
	if err := strictRedirectMKCOL(ctx, t, parent); err != nil {
		return "", "", "", err
	}
	targetA := parent + "/a.txt"
	targetB := parent + "/b.txt"
	if err := strictRedirectPut(ctx, t, targetA, "target-a\n"); err != nil {
		return "", "", "", err
	}
	if err := strictRedirectPut(ctx, t, targetB, "target-b\n"); err != nil {
		return "", "", "", err
	}
	reference := parent + "/ref"
	created, err := strictRedirectCreate(ctx, t, reference, "a.txt", "temporary", label+" setup", false)
	if err != nil || !created {
		return "", "", "", err
	}
	return parent, reference, label, nil
}

func strictRedirectUpdateTargetRun(ctx context.Context, t *harness.T) (bool, error) {
	_, reference, label, err := strictRedirectSetupUpdate(ctx, t, "target")
	if err != nil {
		return false, err
	}
	response, err := strictRedirectSendUpdate(ctx, t, reference, strictRedirectUpdateBody("b.txt", ""), false, label+" default")
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s profile skipped: UPDATEREDIRECTREF returned HTTP %d", label, response.Status)
		return false, nil
	}
	if !strictRedirectExpectResponse(t, label+" default update", response, http.StatusFound, reference, reference, "a.txt") {
		return false, fmt.Errorf("%s default update response differs", label)
	}
	state, err := strictRedirectReadState(ctx, t, reference, label+" default rollback")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" default rollback", state, "a.txt", "temporary"); err != nil {
		return false, err
	}
	response, err = strictRedirectSendUpdate(ctx, t, reference, strictRedirectUpdateBody("b.txt", ""), true, label+" target")
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s profile skipped: UPDATEREDIRECTREF returned HTTP %d", label, response.Status)
		return false, nil
	}
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s target update returned HTTP %d, want 2xx", label, response.Status)
		return false, fmt.Errorf("%s target update returned HTTP %d", label, response.Status)
	}
	state, err = strictRedirectReadState(ctx, t, reference, label+" target updated")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" target updated", state, "b.txt", "temporary"); err != nil {
		return false, err
	}
	get, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
	if err != nil {
		return false, err
	}
	if !strictRedirectExpectResponseTargets(t, label+" updated GET", get, http.StatusFound, reference, reference, "b.txt", "a.txt") {
		return false, fmt.Errorf("%s updated GET response differs", label)
	}
	return true, nil
}

func strictRedirectUpdateEmptyRun(ctx context.Context, t *harness.T) (bool, error) {
	_, reference, label, err := strictRedirectSetupUpdate(ctx, t, "empty")
	if err != nil {
		return false, err
	}
	response, err := strictRedirectSendUpdate(ctx, t, reference, strictRedirectUpdateBody("", ""), true, label+" empty")
	if err != nil {
		return false, err
	}
	if response.Status == http.StatusMethodNotAllowed || response.Status == http.StatusNotImplemented {
		t.Notef("%s profile skipped: UPDATEREDIRECTREF returned HTTP %d", label, response.Status)
		return false, nil
	}
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s empty update returned HTTP %d, want 2xx", label, response.Status)
		return false, fmt.Errorf("%s empty update returned HTTP %d", label, response.Status)
	}
	state, err := strictRedirectReadState(ctx, t, reference, label+" empty updated")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" empty updated", state, "a.txt", "temporary"); err != nil {
		return false, err
	}
	get, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
	if err != nil {
		return false, err
	}
	if !strictRedirectExpectResponse(t, label+" empty GET", get, http.StatusFound, reference, reference, "a.txt") {
		return false, fmt.Errorf("%s empty GET response differs", label)
	}
	return true, nil
}

func strictRedirectUpdateLifetimeRun(ctx context.Context, t *harness.T) (bool, error) {
	_, reference, label, err := strictRedirectSetupUpdate(ctx, t, "lifetime")
	if err != nil {
		return false, err
	}
	response, err := strictRedirectSendUpdate(ctx, t, reference, strictRedirectUpdateBody("", "permanent"), true, label+" lifetime")
	if err != nil {
		return false, err
	}
	if response.Status >= 400 && response.Status < 500 {
		state, readErr := strictRedirectReadState(ctx, t, reference, label+" refused rollback")
		if readErr != nil {
			return false, readErr
		}
		if err := strictRedirectExpectState(t, label+" refused rollback", state, "a.txt", "temporary"); err != nil {
			return false, err
		}
		t.Notef("%s optional lifetime update skipped: UPDATEREDIRECTREF returned HTTP %d", label, response.Status)
		return false, nil
	}
	if response.Status < 200 || response.Status >= 300 {
		t.Errorf("%s lifetime update returned HTTP %d, want 2xx or optional 4xx", label, response.Status)
		return false, fmt.Errorf("%s lifetime update returned HTTP %d", label, response.Status)
	}
	state, err := strictRedirectReadState(ctx, t, reference, label+" lifetime updated")
	if err != nil {
		return false, err
	}
	if err := strictRedirectExpectState(t, label+" lifetime updated", state, "a.txt", "permanent"); err != nil {
		return false, err
	}
	get, err := t.Fixtures.RequestNoRedirect(ctx, "GET", reference, nil, nil)
	if err != nil {
		return false, err
	}
	if !strictRedirectExpectResponse(t, label+" permanent GET", get, http.StatusMovedPermanently, reference, reference, "a.txt") {
		return false, fmt.Errorf("%s permanent GET response differs", label)
	}
	return true, nil
}

func strictRedirectUpdatesRun(ctx context.Context, t *harness.T) error {
	count := 0
	for _, run := range []func(context.Context, *harness.T) (bool, error){strictRedirectUpdateTargetRun, strictRedirectUpdateEmptyRun, strictRedirectUpdateLifetimeRun} {
		counted, err := run(ctx, t)
		if err != nil {
			return err
		}
		if counted {
			count++
		}
	}
	return strictInvalidOrderingFinish("19g.7 UPDATEREDIRECTREF", count)
}
